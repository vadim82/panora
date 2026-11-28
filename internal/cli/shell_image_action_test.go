package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/desktop"
	"github.com/vadim82/panora/internal/playback"
)

func TestShellImageActionsUseTheObservedWallpaper(t *testing.T) {
	options, socket := serviceFixture(t)
	launchService(t, options, socket, func(_ context.Context) (desktop.WallpaperBackend, error) {
		return &fakeWallpaperBackend{}, nil
	})
	first := cliStatus(t, socket, "next")
	invoke := func(action string, target control.Status, want string) {
		t.Helper()
		var result shellImageActionResult
		for range 10 {
			var out, diagnostics bytes.Buffer
			err := Execute(t.Context(), []string{"shell", "image-action", action, "--socket", socket,
				"--instance", target.InstanceID, "--history", target.Current.ID, "--image-id",
				strconv.FormatInt(target.Current.ImageID, 10)}, &out, &diagnostics)
			if err != nil || diagnostics.Len() != 0 {
				t.Fatalf("%s failed: %v %s", action, err, &diagnostics)
			}
			if err := json.Unmarshal(out.Bytes(), &result); err != nil || bytes.Contains(out.Bytes(), []byte(target.Current.Path)) {
				t.Fatalf("invalid shell response: %s", &out)
			}
			if result.Outcome != "busy" {
				break
			}
			time.Sleep(time.Millisecond)
		}
		if result.Version != 1 || result.Instance != target.InstanceID || result.Outcome != want {
			t.Fatalf("%s outcome = %+v, want %q", action, result, want)
		}
	}
	invoke("save", first, "save_folder")
	config, err := control.ReadConfiguration(t.Context(), socket)
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if _, err := control.UpdateConfiguration(t.Context(), socket, playback.UpdateConfigurationRequest{
		Revision: config.Revision, SaveFolder: &folder,
	}); err != nil {
		t.Fatal(err)
	}
	invoke("save", first, "saved")
	invoke("save", first, "already_saved")
	files, err := filepath.Glob(filepath.Join(folder, "*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("saved wallpapers: %v %v", files, err)
	}
	second := cliStatus(t, socket, "next")
	invoke("save", first, "current_changed")
	invoke("exclude", first, "current_changed")
	invoke("exclude", second, "excluded")
	latest := cliStatus(t, socket, "status")
	if !latest.CurrentExcluded || latest.Current.ID != second.Current.ID ||
		latest.HistoryLength != second.HistoryLength || !latest.Paused {
		t.Fatalf("image action changed playback: %+v", latest)
	}
}
