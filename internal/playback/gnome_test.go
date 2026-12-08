package playback

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/desktop"
	"github.com/vadim82/panora/internal/sources/local"
)

func TestGNOMEPlaybackDispatchBoundary(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	writes := filepath.Join(t.TempDir(), "wallpaper-writes")
	t.Setenv("PANORA_TEST_WRITES", writes)
	t.Setenv("PANORA_TEST_DARK_WRITE_FAILS", "")
	t.Setenv("PANORA_TEST_WRITABLE", "false")
	t.Setenv("PANORA_TEST_MISMATCH", "")
	setter := `#!/bin/sh
case "$1" in
  writable) echo "$PANORA_TEST_WRITABLE" ;;
  set)
    printf '%s\n' "$3" >> "$PANORA_TEST_WRITES"
    if [ "$3" = picture-uri-dark ] && [ -n "$PANORA_TEST_DARK_WRITE_FAILS" ]; then exit 1; fi
    printf '%s\n' "$4" > "$PANORA_TEST_WRITES-$3" ;;
  get) if [ "$3" = "$PANORA_TEST_MISMATCH" ]; then echo "incorrect"; exit 0; fi
       IFS= read -r value < "$PANORA_TEST_WRITES-$3" && printf '%s\n' "$value" ;;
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
		name, action, reason string
		options              desktop.DisplayOptions
		request              actionOptions
	}{
		{"next", "next", "picture-options is locked", desktop.DisplayOptions{Fit: "crop"}, actionOptions{}},
		{"scheduled", "next", "choose Fit", desktop.DisplayOptions{Fit: "auto", Upscale: true}, actionOptions{automatic: true}},
		{"replay", "replay", "picture-options is locked", desktop.DisplayOptions{Fit: "contain"}, actionOptions{historyID: before.History[0].ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service.request.Options = tc.options
			service.nextAt = time.Now().Add(-time.Second)
			status, err := service.perform(t.Context(), tc.action, tc.request)
			var failure *Error
			if !errors.As(err, &failure) || failure.Code != "apply_failed" || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("expected actionable rejection before dispatch, got %v", err)
			}
			if status.Paused || status.Uncertain || !reflect.DeepEqual(saved(), before) || readWrites() != originalWrites {
				t.Fatalf("unsupported options changed playback or reached GSettings: %+v", status)
			}
		})
	}

	service.request.Options = desktop.DisplayOptions{Fit: "crop"}
	t.Setenv("PANORA_TEST_WRITABLE", "true")
	t.Setenv("PANORA_TEST_DARK_WRITE_FAILS", "1")
	status, err := service.Action(t.Context(), "next")
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != "apply_uncertain" || !status.Paused || !status.Uncertain {
		t.Fatalf("partial GNOME write did not pause playback: %+v, %v", status, err)
	}
	uncertain := saved()
	if !uncertain.Paused || uncertain.Pending == nil || uncertain.Cursor != before.Cursor ||
		!reflect.DeepEqual(uncertain.History, before.History) ||
		readWrites() != originalWrites+"picture-options\npicture-uri\npicture-uri-dark\n" {
		t.Fatalf("partial write should preserve the new intent and existing history: %+v", uncertain)
	}

	t.Setenv("PANORA_TEST_WRITABLE", "false")
	status, err = service.Action(t.Context(), "next")
	if !errors.As(err, &failure) || failure.Code != "apply_failed" || !status.Paused || !status.Uncertain ||
		!reflect.DeepEqual(saved(), uncertain) || readWrites() != originalWrites+"picture-options\npicture-uri\npicture-uri-dark\n" {
		t.Fatalf("unsupported options overwrote the previous uncertain intent: %+v, %v", status, err)
	}
	// A readback mismatch after successful writes must also preserve History.
	t.Setenv("PANORA_TEST_WRITABLE", "true")
	t.Setenv("PANORA_TEST_DARK_WRITE_FAILS", "")
	for _, key := range []string{"picture-options", "picture-uri-dark"} {
		t.Setenv("PANORA_TEST_MISMATCH", key)
		status, err = service.Action(t.Context(), "next")
		if !errors.As(err, &failure) || failure.Code != "apply_uncertain" || !status.Uncertain || !reflect.DeepEqual(saved().History, before.History) {
			t.Fatalf("accepted unconfirmed %s: %+v, %v", key, status, err)
		}
	}
	t.Setenv("PANORA_TEST_MISMATCH", "")
	act(t, service, "next")
	if state := saved(); state.Pending != nil || len(state.History) != len(before.History)+1 {
		t.Fatalf("confirmed Crop did not advance History: %+v", state)
	}
}

func TestGNOMEVideoRestoreAcknowledgement(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("GNOME backend requires Linux")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	log := filepath.Join(t.TempDir(), "plays")
	t.Setenv("TEST_PLAYS", log)
	for name, command := range map[string]string{
		"gsettings": "echo true",
		"ffprobe":   "exit 1", "ffmpeg": "exit 1",
		"gdbus": `case "$8" in
    *.CoverageReady) echo 'Error: GDBus.Error:org.freedesktop.DBus.Error.UnknownMethod: legacy' >&2; exit 1 ;;
    *.NameHasOwner|*.Ready) echo '(true,)' ;;
    *.Play) echo play >> "$TEST_PLAYS"; echo "$TEST_PLAY_REPLY" ;;
    *) exit 1 ;;
esac`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+command), 0700); err != nil {
			t.Fatal(err)
		}
	}
	video := &desktop.GNOMEVideo{}
	t.Cleanup(video.Close)
	selected, err := (desktop.Adapters{GNOMEVideo: video}).Select(t.Context(), "gnome")
	if err != nil {
		t.Fatal(err)
	}
	service := openVideoTestService(t, selected.Backend)
	t.Setenv("TEST_PLAY_REPLY", "(true,)")
	act(t, service, "next")

	saved := func() State {
		t.Helper()
		state, err := LoadState(service.request.StatePath)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	var failure *Error
	for _, paused := range []bool{true, false} {
		if !paused {
			act(t, service, "resume")
		}
		prior, deadline := saved(), service.nextAt
		t.Setenv("TEST_PLAY_REPLY", "(false,)")
		if err := service.RestoreGNOMEVideo(t.Context()); !errors.As(err, &failure) || failure.Code != "desktop_refresh_failed" {
			t.Fatalf("renderer rejection was not reported: %v", err)
		}
		if status := service.Status(); status.Uncertain || status.Paused != paused || !reflect.DeepEqual(saved(), prior) || !deadline.Equal(service.nextAt) {
			t.Fatalf("renderer rejection changed accepted playback: %+v", status)
		}
		// A second profile change reapplies the same accepted clip without navigation.
		t.Setenv("TEST_PLAY_REPLY", "(true,)")
		if err := service.RestoreGNOMEVideo(t.Context()); err != nil || service.Status().LastError != nil || !reflect.DeepEqual(saved(), prior) || !deadline.Equal(service.nextAt) {
			t.Fatalf("profile retry failed to recover: %v %+v", err, service.Status())
		}
	}
	prior := saved()
	t.Setenv("TEST_PLAY_REPLY", "")
	if err := service.RestoreGNOMEVideo(t.Context()); !errors.As(err, &failure) || failure.Code != "apply_uncertain" {
		t.Fatalf("missing acknowledgement was not uncertain: %v", err)
	}
	uncertain := saved()
	if !service.Status().Uncertain || !uncertain.Paused || uncertain.Pending == nil || !reflect.DeepEqual(prior.History, uncertain.History) || prior.Cursor != uncertain.Cursor {
		t.Fatalf("lost reply did not preserve uncertain intent: %+v", uncertain)
	}
	t.Setenv("TEST_PLAY_REPLY", "(true,)")
	if err := service.RestoreGNOMEVideo(t.Context()); err != nil || !reflect.DeepEqual(uncertain, saved()) {
		t.Fatalf("observer changed an uncertain apply: %v %+v", err, saved())
	}
	plays, err := os.ReadFile(log)
	if err != nil || strings.Count(string(plays), "play\n") != 6 {
		t.Fatalf("expected six Play calls including both profile retries: %q, %v", plays, err)
	}
	t.Setenv("TEST_PLAY_REPLY", "(false,)")
	if _, err := service.Action(t.Context(), "next"); !errors.As(err, &failure) || failure.Code != "apply_failed" || !reflect.DeepEqual(uncertain, saved()) {
		t.Fatalf("rejected navigation lost the earlier uncertain intent: %v %+v", err, saved())
	}
}

func TestGNOMEAcceptedDecoderLossPreservesPlayback(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("GNOME session probe requires Linux")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	for name, body := range map[string]string{
		"gsettings": "echo true",
		"ffmpeg":    "exit 1", "ffprobe": "exit 1",
		"gdbus": `case "$8" in
  *.NameHasOwner|*.CoverageReady) ;;
  *.PlayWithCoverage) [ "${11}" = "$TEST_THRESHOLD" ] || exit 1; printf %s "$TEST_FAILURE" >&4 ;;
  *) exit 1 ;;
esac
echo '(true,)'`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	video := &desktop.GNOMEVideo{}
	selection, err := (desktop.Adapters{GNOMEVideo: video}).Select(t.Context(), "gnome")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	fixtureFile(t, filepath.Join(root, "clip.mp4"), []byte("test video"))
	poster := filepath.Join(t.TempDir(), "poster.png")
	writeScanImage(t, poster, 2, 2)
	service := openTestService(t, Request{
		ConfigPath: writeNextConfig(t, root), StatePath: filepath.Join(t.TempDir(), "state.db"),
		CachePath: t.TempDir(), Source: local.Provider{}, GNOMEVideo: video,
		InspectLocalVideo: func(context.Context, string, int) (image.Point, []byte, error) {
			data, err := os.ReadFile(poster)
			return image.Pt(2, 2), data, err
		},
	}, func(context.Context) (desktop.WallpaperBackend, error) { return selection.Backend, nil }, time.Hour, true)
	t.Setenv("TEST_FAILURE", "")
	t.Setenv("TEST_THRESHOLD", "85")
	act(t, service, "next")
	for _, mode := range []string{"pause", "resume"} {
		before := act(t, service, mode)
		saved, err := LoadState(service.request.StatePath)
		if err != nil {
			t.Fatal(err)
		}
		// A live preference edit must preserve the accepted playback state and
		// deadline checked below. Each later restore uses the edited threshold.
		if _, err := service.UpdateConfiguration(t.Context(), UpdateConfigurationRequest{
			Revision: settings(t, service).Revision, CoveragePausePercent: configValue(0),
		}); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TEST_THRESHOLD", "0")
		t.Setenv("TEST_FAILURE", "F")
		if err := service.RestoreGNOMEVideo(t.Context()); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for !video.Failed(before.Current.Path) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		after := service.Status()
		if !strings.Contains(strings.Join(after.Warnings, " "), "GNOME stopped playing the current video") {
			t.Fatalf("missing decoder diagnostic: %+v", after.Warnings)
		}
		if after.HistoryLength != before.HistoryLength || after.HistoryCursor != before.HistoryCursor ||
			!reflect.DeepEqual(after.Current, before.Current) || !reflect.DeepEqual(after.NextAt, before.NextAt) ||
			after.Paused != before.Paused || after.Uncertain || after.LastError != nil {
			t.Fatalf("decoder loss changed accepted playback: before=%+v after=%+v", before, after)
		}
		if actual, err := LoadState(service.request.StatePath); err != nil || !reflect.DeepEqual(actual, saved) {
			t.Fatalf("decoder loss changed saved state: %+v, %v", actual, err)
		}
		t.Setenv("TEST_FAILURE", "")
		if err := service.RestoreGNOMEVideo(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(service.Status().Warnings, before.Warnings) {
			t.Fatal("successful replacement did not clear the decoder diagnostic")
		}
	}
}
