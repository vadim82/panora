package menubar

import (
	"context"
	"sync"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
)

type neighborKey struct {
	accepted          previewKey
	history, prepared uint64
	config            string
	previous, next    playback.HistoryReference
}

func neighboringPreviews(status control.Status) neighborKey {
	if status.Busy || status.Uncertain || status.SetupRequired || status.LastError != nil {
		return neighborKey{}
	}
	accepted, _ := currentPreview(status)
	key := neighborKey{
		accepted: accepted, history: status.HistoryPreviewRevision, prepared: status.PreparedNextRevision,
		config: status.PreparedNextConfigRevision,
	}
	if status.PreviousHistory != nil {
		key.previous = *status.PreviousHistory
	}
	if status.ForwardHistory != nil {
		key.next = *status.ForwardHistory
	}
	if status.PreparedNextImageID > 0 && (key.next.ImageID != status.PreparedNextImageID ||
		key.next.ContentRevision != status.PreparedNextPreviewContent) {
		key.next = playback.HistoryReference{
			ImageID: status.PreparedNextImageID, ContentRevision: status.PreparedNextPreviewContent,
		}
	}
	return key
}

type neighborRequest struct {
	view           uint64
	key            neighborKey
	cancel         context.CancelFunc
	result         <-chan neighborResult
	previous, next []byte
}

type neighborResult struct {
	previous, next []byte
}

func (p *neighborRequest) reset(ctx context.Context, s *Session, visibility *Visibility, worker *sync.WaitGroup, view uint64, key neighborKey) {
	if p.view == view && p.key == key {
		return
	}
	if p.cancel != nil {
		p.cancel()
	}
	*p = neighborRequest{view: view, key: key}
	if key.previous.ImageID <= 0 && key.next.ImageID <= 0 {
		return
	}

	ctx, cancel := context.WithCancel(ctx)
	result := make(chan neighborResult, 1)
	p.cancel, p.result = cancel, result
	worker.Go(func() {
		defer cancel()
		read := func(ref playback.HistoryReference) []byte {
			if ctx.Err() != nil || visibility.current() != view {
				return nil
			}
			return readNeighbor(ctx, s.socket, ref)
		}
		// The service uses one cache lock for thumbnail decoding.
		previous := read(key.previous)
		next := read(key.next)
		result <- neighborResult{previous: previous, next: next}
	})
}

func readNeighbor(ctx context.Context, socket string, ref playback.HistoryReference) []byte {
	if ref.ImageID <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	preview, err := readThumbnail(ctx, func(ctx context.Context) (playback.ImagePreview, error) {
		attempt, done := context.WithTimeout(ctx, time.Second)
		defer done()
		if ref.ID == "" {
			return control.ReadPreview(attempt, socket, ref.ImageID)
		}
		return control.ReadNeighborPreview(attempt, socket, ref.ImageID, ref.ID)
	})
	if err != nil || !validThumbnail(preview, ref.ImageID, ref.ContentRevision) {
		return nil
	}
	return preview.Data
}
