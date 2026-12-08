package playback

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func TestRotatedVideoMatchesPortraitMonitorAndPreviewsUpright(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("exercises the Linux FFmpeg inspector")
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is unavailable")
		}
	}
	root, err := filepath.Abs("../../testdata/video")
	if err != nil {
		t.Fatal(err)
	}
	display := desktop.DisplayGeometry{Width: 810, Height: 1080, Scale: 1}
	backend := &videoTestBackend{available: true}
	service := openTestService(t, Request{
		ConfigPath: writeNextConfig(t, root), StatePath: filepath.Join(t.TempDir(), "state.db"),
		CachePath: t.TempDir(), Source: local.Provider{},
		InspectCapabilities: func(context.Context, string) (desktop.Capabilities, error) {
			return desktop.Capabilities{State: "ready", Geometry: desktop.Geometry{
				State: "known", Displays: []desktop.DisplayGeometry{display},
			}}, nil
		},
	}, func(context.Context) (desktop.WallpaperBackend, error) { return backend, nil }, time.Hour, true)
	before := settings(t, service)
	if _, err := service.UpdateConfiguration(t.Context(), UpdateConfigurationRequest{
		Revision: before.Revision, Ratio: configValue("monitor"),
	}); err != nil {
		t.Fatal(err)
	}
	refreshForTest(t, service)
	act(t, service, "next")
	history, err := service.History(t.Context(), "", 1)
	if err != nil || len(history.Entries) != 1 {
		t.Fatalf("portrait video history: %+v, %v", history, err)
	}
	entry := history.Entries[0]
	if entry.Dimensions == nil || entry.Dimensions.Width != 180 || entry.Dimensions.Height != 240 {
		t.Fatalf("unexpected display dimensions: %+v", entry.Dimensions)
	}
	preview, err := service.Preview(t.Context(), entry.ImageID)
	if err != nil || !preview.Available || preview.Width != 180 || preview.Height != 240 {
		t.Fatalf("unexpected portrait poster %dx%d: %v", preview.Width, preview.Height, err)
	}
	pixels, err := png.Decode(bytes.NewReader(preview.Data))
	if err != nil {
		t.Fatal(err)
	}
	topR, _, topB, _ := pixels.At(90, 60).RGBA()
	bottomR, _, bottomB, _ := pixels.At(90, 180).RGBA()
	if topR >= topB || bottomB >= bottomR {
		t.Fatal("expected the coded blue right half above the red left half after rotation")
	}
	display.Width, display.Height = display.Height, display.Width
	if _, err := service.ReplayHistory(t.Context(), entry.ID); err == nil || backend.calls != 1 {
		t.Fatal("landscape monitor accepted the portrait clip")
	}
}
