package playback

import (
	"context"
	"time"

	"github.com/vadim82/panora/internal/desktop"
	"github.com/vadim82/panora/internal/localfiles"
)

// RunCoveragePause manages only the renderer's display of an accepted local
// video. It shares neither the rotation timer nor Panora's playback pause.
func (s *Service) RunCoveragePause(ctx context.Context) {
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	var pause desktop.CoveragePause
	defer func() {
		release, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		pause.Release(release)
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.statusMu.RLock()
			settings, status := s.effectiveSettings, s.status
			s.statusMu.RUnlock()
			if status.Busy {
				continue
			}
			path := ""
			if (settings.Backend == "auto" || settings.Backend == "omarchy") &&
				!status.Uncertain && status.Current != nil && localfiles.IsMP4(status.Current.Path) {
				path = status.Current.Path
			}
			sample, cancel := context.WithTimeout(ctx, time.Second)
			pause.Update(sample, path, settings.CoveragePausePercent)
			cancel()
		}
	}
}
