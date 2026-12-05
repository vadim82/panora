package playback

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/desktop"
)

func TestGNOMEPlaybackDispatchBoundary(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	writes := filepath.Join(t.TempDir(), "wallpaper-writes")
	t.Setenv("PANORA_TEST_WRITES", writes)
	t.Setenv("PANORA_TEST_DARK_WRITE_FAILS", "")
	setter := `#!/bin/sh
case "$1" in
  set)
    printf '%s\n' "$3" >> "$PANORA_TEST_WRITES"
    if [ "$3" = picture-uri-dark ] && [ -n "$PANORA_TEST_DARK_WRITE_FAILS" ]; then exit 1; fi
    printf '%s\n' "$4" > "$PANORA_TEST_WRITES-$3" ;;
  get) IFS= read -r value < "$PANORA_TEST_WRITES-$3" && printf '%s\n' "$value" ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gsettings"), []byte(setter), 0700); err != nil {
		t.Fatal(err)
	}
	service, _ := testService(t, desktop.GNOMEBackend{})
	act(t, service, "next")
	act(t, service, "resume")

	saved := func() State {
		t.Helper()
		state, err := LoadState(service.request.StatePath)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	readWrites := func() string {
		t.Helper()
		data, err := os.ReadFile(writes)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	before, originalWrites := saved(), readWrites()
	for _, tc := range []struct {
		name, action string
		options      desktop.DisplayOptions
		request      actionOptions
	}{
		{"next", "next", desktop.DisplayOptions{Fit: "crop"}, actionOptions{}},
		{"scheduled", "next", desktop.DisplayOptions{Fit: "auto", Upscale: true}, actionOptions{automatic: true}},
		{"replay", "replay", desktop.DisplayOptions{Fit: "contain"}, actionOptions{historyID: before.History[0].ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service.request.Options = tc.options
			service.nextAt = time.Now().Add(-time.Second)
			status, err := service.perform(t.Context(), tc.action, tc.request)
			var failure *Error
			if !errors.As(err, &failure) || failure.Code != "apply_failed" || !strings.Contains(err.Error(), "desktop.fit") {
				t.Fatalf("expected actionable rejection before dispatch, got %v", err)
			}
			if status.Paused || status.Uncertain || !reflect.DeepEqual(saved(), before) || readWrites() != originalWrites {
				t.Fatalf("unsupported options changed playback or reached GSettings: %+v", status)
			}
		})
	}

	service.request.Options = desktop.DisplayOptions{Fit: "auto"}
	t.Setenv("PANORA_TEST_DARK_WRITE_FAILS", "1")
	status, err := service.Action(t.Context(), "next")
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != "apply_uncertain" || !status.Paused || !status.Uncertain {
		t.Fatalf("partial GNOME write did not pause playback: %+v, %v", status, err)
	}
	uncertain := saved()
	if !uncertain.Paused || uncertain.Pending == nil || uncertain.Cursor != before.Cursor ||
		!reflect.DeepEqual(uncertain.History, before.History) ||
		readWrites() != originalWrites+"picture-uri\npicture-uri-dark\n" {
		t.Fatalf("partial write should preserve the new intent and existing history: %+v", uncertain)
	}

	service.request.Options = desktop.DisplayOptions{Fit: "crop"}
	status, err = service.Action(t.Context(), "next")
	if !errors.As(err, &failure) || failure.Code != "apply_failed" || !status.Paused || !status.Uncertain ||
		!reflect.DeepEqual(saved(), uncertain) || readWrites() != originalWrites+"picture-uri\npicture-uri-dark\n" {
		t.Fatalf("unsupported options overwrote the previous uncertain intent: %+v, %v", status, err)
	}
}
