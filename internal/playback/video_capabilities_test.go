package playback

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/desktop"
	"github.com/vadim82/panora/internal/sources/local"
)

type videoTestBackend struct {
	fakeWallpaperBackend
	available bool
}

func (b *videoTestBackend) LocalVideo(context.Context) desktop.VideoCapability {
	return desktop.VideoCapability{Available: b.available}
}

func openVideoTestService(t *testing.T, backend desktop.WallpaperBackend) *Service {
	t.Helper()
	root := t.TempDir()
	clip := filepath.Join(root, "loop.mp4")
	if err := os.WriteFile(clip, []byte("test video"), 0600); err != nil {
		t.Fatal(err)
	}
	poster := filepath.Join(t.TempDir(), "poster.png")
	writeScanImage(t, poster, 2, 2)
	return openTestService(t, Request{
		ConfigPath: writeNextConfig(t, root),
		StatePath:  filepath.Join(t.TempDir(), "state.db"),
		CachePath:  t.TempDir(),
		Source:     local.Provider{},
		InspectLocalVideo: func(context.Context, string, int) (image.Point, []byte, error) {
			data, err := os.ReadFile(poster)
			return image.Pt(2, 2), data, err
		},
	}, func(context.Context) (desktop.WallpaperBackend, error) {
		return backend, nil
	}, time.Hour, true)
}

func TestPlaybackUsesAdapterVideoCapability(t *testing.T) {
	backend := &videoTestBackend{available: true}
	service := openVideoTestService(t, backend)
	refreshForTest(t, service)
	config, _, err := LoadConfig(service.request.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	choice, failure := service.selectFresh(t.Context(), config, func(string) {})
	if failure != nil || filepath.Ext(choice.path) != ".mp4" {
		t.Fatalf("video-capable adapter could not prepare the clip: %v", failure)
	}

	backend.available = false
	if failure := service.applyChoice(t.Context(), choice); failure == nil || failure.Code != "apply_failed" ||
		backend.calls != 0 || service.state.Pending != nil {
		t.Fatalf("video readiness lost before dispatch: failure=%v calls=%d intent=%+v", failure, backend.calls, service.state.Pending)
	}
	backend.available = true
	status, err := service.Action(t.Context(), "next")
	if err != nil || status.HistoryLength != 1 || backend.calls != 1 {
		t.Fatalf("ready adapter did not accept the clip: %+v, %v", status, err)
	}
	backend.available = false
	_, err = service.perform(t.Context(), "replay", actionOptions{historyID: service.state.History[0].ID})
	if err == nil || backend.calls != 1 || service.state.Pending != nil {
		t.Fatalf("replay dispatched with video unavailable: %v", err)
	}
	pools, err := service.candidatePools(t.Context(), config, maxCatalogCandidates, func(string) {})
	if err != nil || len(pools) != 0 {
		t.Fatalf("video stayed eligible when the adapter lost readiness: %+v, %v", pools, err)
	}

	still := &fakeWallpaperBackend{}
	service.resolve = func(context.Context) (desktop.WallpaperBackend, error) { return still, nil }
	_, err = service.Action(t.Context(), "next")
	var playbackErr *Error
	if !errors.As(err, &playbackErr) || still.calls != 0 || service.state.Pending != nil {
		t.Fatalf("still-only adapter dispatched a clip: %v", err)
	}
}
