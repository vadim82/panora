package menubar

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
)

// Visibility carries the latest native popover generation. Closing and opening
// both change the generation, even when multiple UI events share one wakeup.
type Visibility struct {
	view    atomic.Uint64
	changed chan struct{}
}

func NewVisibility() *Visibility {
	return &Visibility{changed: make(chan struct{}, 1)}
}

// Set is called by the native UI event thread.
func (v *Visibility) Set(open bool) uint64 {
	next := v.current()
	if (next%2 != 0) != open {
		next = v.view.Add(1)
		select {
		case v.changed <- struct{}{}:
		default:
		}
	}
	return next
}

func (v *Visibility) current() uint64 { return v.view.Load() }

type Preview struct {
	Source, Resolution string
	Placeholder        string
	Data               []byte
}

type previewKey struct {
	instance, history, revision string
	image                       int64
}

func (k previewKey) valid() bool {
	return k.instance != "" && k.history != "" && k.image > 0 && k.revision != ""
}

func currentPreview(status control.Status) (previewKey, Preview) {
	if status.Current == nil {
		return previewKey{}, Preview{Placeholder: "No wallpaper selected"}
	}
	info := Preview{Placeholder: "Preview unavailable"}
	if image := status.CurrentImage; image != nil {
		info.Source = image.SourceName
		if info.Source == "" {
			info.Source = image.ProviderName
		}
		if dimensions := image.Dimensions; dimensions != nil && dimensions.Width > 0 && dimensions.Height > 0 {
			info.Resolution = fmt.Sprintf("%d × %d", dimensions.Width, dimensions.Height)
		}
	}
	return previewKey{instance: status.InstanceID, history: status.Current.ID,
		revision: status.CurrentPreviewContent, image: status.Current.ImageID}, info
}

type previewRequest struct {
	view   uint64
	key    previewKey
	cancel context.CancelFunc
	result <-chan previewResult
	data   []byte
}

type previewResult struct {
	data     []byte
	detached bool
}

func (p *previewRequest) stop() {
	if p.cancel != nil {
		p.cancel()
	}
}

func (p *previewRequest) start(ctx context.Context, s *Session, visibility *Visibility, worker *sync.WaitGroup) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	result := make(chan previewResult, 1)
	p.cancel, p.result = cancel, result
	key, view := p.key, p.view
	worker.Go(func() {
		defer cancel()
		var response playback.ImagePreview
		var err error
		for delay := 100 * time.Millisecond; ; delay *= 2 {
			if ctx.Err() != nil || visibility.current() != view {
				result <- previewResult{}
				return
			}
			response, err = control.ReadPreview(ctx, s.socket, key.image)
			var typed *control.Error
			if delay > 800*time.Millisecond || !errors.As(err, &typed) || typed.Code != "busy" {
				break
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				result <- previewResult{}
				return
			case <-timer.C:
			}
		}
		if err != nil || response.Version != control.APIVersion || !response.Available || response.ImageID != key.image ||
			response.ContentRevision != key.revision || response.MIMEType != "image/png" ||
			len(response.Data) == 0 || len(response.Data) > playback.MaxPreviewBytes ||
			response.Width < 1 || response.Height < 1 ||
			response.Width > playback.MaxPreviewDimension || response.Height > playback.MaxPreviewDimension {
			result <- previewResult{}
			return
		}
		// The cache route is keyed by image ID. Recheck the service and
		// accepted entry after the read, including when playback changed
		// between status polls.
		status, err := s.status(ctx)
		observed, _ := currentPreview(status)
		checked := previewResult{detached: err != nil && ctx.Err() == nil}
		if err == nil && observed == key {
			checked.data = response.Data
		}
		result <- checked
	})
}
