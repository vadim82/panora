package playback

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/cache"
	"github.com/vadim82/panora/internal/desktop"
	"github.com/vadim82/panora/internal/source"
	"github.com/vadim82/panora/internal/sources/local"
)

func TestGNOMEVideoRetainsBackingStillAcrossEvictionAndRestart(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("GNOME backend probe requires Linux")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("TEST_SETTINGS", t.TempDir())
	t.Setenv("TEST_UNREADABLE", "")
	for name, script := range map[string]string{
		"gdbus":   "echo '(true,)'",
		"ffprobe": "exit 1",
		"ffmpeg":  "exit 1",
		"gsettings": `case "$1" in
  writable) echo true ;;
  set) printf '%s\n' "$4" > "$TEST_SETTINGS/$3" ;;
  get)
    [ "$3" != "$TEST_UNREADABLE" ] || exit 1
    value="''"
    if [ -f "$TEST_SETTINGS/$3" ]; then IFS= read -r value < "$TEST_SETTINGS/$3"; fi
    printf '%s\n' "$value" ;;
  *) exit 1 ;;
esac`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	still := filepath.Join(root, "first.png")
	writeScanImage(t, still, 2, 2)
	request := Request{
		ConfigPath: writeNextConfig(t, root), StatePath: filepath.Join(t.TempDir(), "state.db"),
		CachePath: filepath.Join(t.TempDir(), "cache #'"), Source: local.Provider{},
		InspectLocalVideo: func(context.Context, string, int) (image.Point, []byte, error) {
			data, err := os.ReadFile(still)
			return image.Pt(2, 2), data, err
		},
	}
	open := func() *Service {
		request.GNOMEVideo = &desktop.GNOMEVideo{}
		adapters := desktop.Adapters{GNOMEVideo: request.GNOMEVideo}
		return openTestService(t, request, func(ctx context.Context) (desktop.WallpaperBackend, error) {
			selected, err := adapters.Select(ctx, "gnome")
			return selected.Backend, err
		}, time.Hour, true)
	}
	setLimit := func(service *Service, limit int) {
		t.Helper()
		_, err := service.UpdateConfiguration(t.Context(), UpdateConfigurationRequest{
			Revision: settings(t, service).Revision, CacheMaxImages: &limit,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	checkBacking := func(want string) {
		t.Helper()
		paths, err := desktop.GNOMEBackgroundPaths(t.Context())
		if err != nil || len(paths) != 2 || paths[0] != want || paths[1] != want {
			t.Fatalf("GNOME saved backgrounds = %q, want %q in both slots, error %v", paths, want, err)
		}
		if _, err := os.Stat(want); err != nil {
			t.Fatalf("backing still unavailable: %v", err)
		}
	}

	service := open()
	first := act(t, service, "next").Current
	// An excluded still can continue backing GNOME after it leaves rotation.
	_, err := service.ExcludeCurrent(t.Context(), service.instanceID, HistoryReference{ID: first.ID, ImageID: first.ImageID})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "loop.mp4"), []byte("clip fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	clip := act(t, service, "next").Current
	if filepath.Ext(clip.Path) != ".mp4" {
		t.Fatalf("expected an accepted video, got %q", clip.Path)
	}
	checkBacking(first.Path)

	newStill := filepath.Join(root, "replacement.png")
	writeScanImage(t, newStill, 3, 2)
	content := source.Content{Kind: "local", MediaKind: "image", Path: newStill}
	replacement, err := service.cache.Materialize(t.Context(), content, clip.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_UNREADABLE", "picture-uri-dark")
	setLimit(service, 1)
	if got := cacheStatus(t, service); got.LastApplyError == nil || got.UsageError == nil {
		t.Fatalf("unreadable setting should report incomplete cleanup and unknown usage: %+v", got)
	}
	if _, err := os.Stat(replacement.Path); err != nil {
		t.Fatalf("cleanup removed a file before reading both slots: %v", err)
	}
	t.Setenv("TEST_UNREADABLE", "")
	setLimit(service, 1)
	checkPressure := func(service *Service) {
		t.Helper()
		got := cacheStatus(t, service)
		if got.Usage.State != "protected_over_budget" || got.Usage.Images != 2 || got.Usage.ProtectedImages != 2 || got.LastApplyError != nil {
			t.Fatalf("expected only the accepted video and its backing still: %+v", got)
		}
		checkBacking(first.Path)
	}
	checkPressure(service)
	if _, err := os.Stat(replacement.Path); !os.IsNotExist(err) {
		t.Fatalf("eligible replacement still survived cleanup: %v", err)
	}

	service.Close()
	checkBacking(first.Path)
	service = open()
	checkPressure(service)
	if _, err := service.UpdateConfiguration(t.Context(), UpdateConfigurationRequest{
		Revision: settings(t, service).Revision, CacheMaxBytes: configValue(int64(1)),
	}); err != nil {
		t.Fatal(err)
	}
	if err := service.RestoreGNOMEVideo(t.Context()); err != nil {
		t.Fatalf("restore the accepted clip while over budget: %v", err)
	}
	if status, err := service.ReplayHistory(t.Context(), clip.ID); err != nil || status.Current == nil || status.Current.ID != clip.ID {
		t.Fatalf("replay the same clip while over budget: %+v, %v", status, err)
	}
	checkPressure(service)
	if _, err := service.UpdateConfiguration(t.Context(), UpdateConfigurationRequest{
		Revision: settings(t, service).Revision, CacheMaxBytes: configValue(int64(cache.DefaultMaxBytes)),
	}); err != nil {
		t.Fatal(err)
	}
	setLimit(service, 2)
	if _, err := service.cache.Materialize(t.Context(), content, clip.Path); !errors.Is(err, cache.ErrCapacity) {
		t.Fatalf("materialization should preserve the backing still under pressure: %v", err)
	}
	setLimit(service, 3)
	if next := act(t, service, "next").Current.Path; next != replacement.Path {
		t.Fatalf("expected replacement still %q, got %q", replacement.Path, next)
	}
	setLimit(service, 1)
	checkBacking(replacement.Path)
	if got := cacheStatus(t, service); got.Usage.State != "within_budget" || got.Usage.Images != 1 || got.Usage.ProtectedImages != 1 {
		t.Fatalf("expected only the new accepted still: %+v", got)
	}
	if _, err := os.Stat(first.Path); !os.IsNotExist(err) {
		t.Fatalf("old backing still survived cleanup: %v", err)
	}
}
