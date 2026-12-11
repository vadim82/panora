package menubar

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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
	Title, Source, Resolution string
	Placeholder, History      string
	Cursor                    int
	Loading                   bool
	Data                      []byte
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
	info := Preview{Placeholder: "Preview unavailable", History: status.Current.ID, Cursor: status.HistoryCursor}
	if image := status.CurrentImage; image != nil {
		if image.OriginalPath != "" {
			info.Title = filepath.Base(image.OriginalPath)
		} else if image.ProviderName != "" && image.Image != "" {
			info.Title = image.ProviderName + " " + image.Image
		}
		info.Source = image.SourceName
		if info.Source == "" {
			info.Source = image.ProviderName
		}
		if dimensions := image.Dimensions; dimensions != nil && dimensions.Width > 0 && dimensions.Height > 0 {
			width, height := dimensions.Width, dimensions.Height
			divisor, remainder := width, height
			for remainder != 0 {
				divisor, remainder = remainder, divisor%remainder
			}
			info.Resolution = fmt.Sprintf("%d × %d · %d:%d", width, height, width/divisor, height/divisor)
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

// Retry only read-only thumbnail requests. The caller limits total time and
// cancels on dismissal or a change to the accepted entry.
func readThumbnail(ctx context.Context, read func(context.Context) (playback.ImagePreview, error)) (playback.ImagePreview, error) {
	for delay := 100 * time.Millisecond; ; delay = min(2*time.Second, delay*2) {
		if ctx.Err() != nil {
			return playback.ImagePreview{}, ctx.Err()
		}
		response, err := read(ctx)
		var typed *control.Error
		if !errors.Is(err, context.DeadlineExceeded) && (!errors.As(err, &typed) || (typed.Code != "busy" && typed.Code != "timeout")) {
			return response, err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return playback.ImagePreview{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func (p *previewRequest) start(ctx context.Context, s *Session, visibility *Visibility, worker *sync.WaitGroup) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	result := make(chan previewResult, 1)
	p.cancel, p.result = cancel, result
	key, view := p.key, p.view
	worker.Go(func() {
		defer cancel()
		response, err := readThumbnail(ctx, func(ctx context.Context) (playback.ImagePreview, error) {
			if visibility.current() != view {
				return playback.ImagePreview{}, context.Canceled
			}
			return control.ReadPreview(ctx, s.socket, key.image)
		})
		if err != nil || !validThumbnail(response, key.image, key.revision) {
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

func validThumbnail(preview playback.ImagePreview, image int64, revision string) bool {
	return preview.Version == control.APIVersion && preview.Available && preview.ImageID == image &&
		(revision == "" || preview.ContentRevision == revision) &&
		preview.MIMEType == "image/png" && len(preview.Data) > 0 && len(preview.Data) <= playback.MaxPreviewBytes &&
		preview.Width > 0 && preview.Height > 0 &&
		preview.Width <= playback.MaxPreviewDimension && preview.Height <= playback.MaxPreviewDimension
}
