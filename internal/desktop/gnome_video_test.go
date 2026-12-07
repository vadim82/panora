package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestGNOMEVideoReadinessAndLease(t *testing.T) {
	fakeBackendCommands(t, map[string]string{
		"gdbus": `test "$4" = org.gnome.Shell || exit 1
case "$8" in
  io.github.vadim82.Panora.Video1.Ready) printf '(%s,)\n' "$TEST_READY" ;;
  io.github.vadim82.Panora.Video1.Play)
    test "$9" = 3 && test "${10}" = 4 && test -S /dev/fd/4 || exit 1
    IFS= read -r data <&3 && test "$data" = fixture || exit 1
    printf '%s' "$TEST_MARKER" >&4
    printf '(%s,)\n' "$TEST_ACCEPTED"
    exit "${TEST_EXIT:-0}" ;;
  *) exit 1 ;;
esac`,
		"ffprobe": "exit 1", "ffmpeg": "exit 1",
	})
	backend := GNOMEBackend{video: &GNOMEVideo{}}
	t.Cleanup(backend.video.Close)
	t.Setenv("TEST_READY", "false")
	if backend.LocalVideo(t.Context()).Available {
		t.Fatal("inactive renderer reported ready")
	}
	t.Setenv("TEST_READY", "true")
	if capability := backend.LocalVideo(t.Context()); !capability.Available || capability.CoveragePause {
		t.Fatalf("unexpected capability: %+v", capability)
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	if err := os.WriteFile(path, []byte("fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_MARKER", "")
	t.Setenv("TEST_ACCEPTED", "true")
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{}); err != nil {
		t.Fatal(err)
	}
	first := backend.video.lease
	<-backend.video.observed
	if backend.video.Failed(path) {
		t.Fatal("ordinary lease EOF reported decoder loss")
	}
	t.Setenv("TEST_MARKER", "F")
	t.Setenv("TEST_ACCEPTED", "false")
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{}); !errors.Is(err, ErrGNOMEVideoRejected) || first != backend.video.lease {
		t.Fatal("failed replacement changed the accepted lease")
	}
	if backend.video.Failed(path) {
		t.Fatal("unaccepted replacement marked the current renderer failed")
	}
	t.Setenv("TEST_EXIT", "1")
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{}); err == nil || errors.Is(err, ErrGNOMEVideoRejected) {
		t.Fatalf("failed transport did not take precedence over reply text: %v", err)
	}
	t.Setenv("TEST_EXIT", "0")
	t.Setenv("TEST_ACCEPTED", "invalid")
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{}); err == nil || errors.Is(err, ErrGNOMEVideoRejected) {
		t.Fatalf("malformed reply treated as a definite outcome: %v", err)
	}
	if _, err := first.Stat(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_ACCEPTED", "true")
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("previous lease remains open: %v", err)
	}
	<-backend.video.observed
	if !backend.video.Failed(path) || backend.video.Failed(path+".other") {
		t.Fatal("failure queued before the reply did not identify the accepted clip")
	}
	t.Setenv("TEST_MARKER", "?")
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{}); err != nil {
		t.Fatal(err)
	}
	<-backend.video.observed
	if backend.video.Failed(path) {
		t.Fatal("fresh lease retained the prior failure or treated unrelated data as a failure")
	}
	second := backend.video.lease
	backend.video.Close()
	if _, err := second.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("lease remains open on shutdown: %v", err)
	}
}

func TestGNOMEVideoObserverReportsRendererRecovery(t *testing.T) {
	fakeBackendCommands(t, map[string]string{
		"gdbus": `printf '%s\n' 'The name io.github.vadim82.Panora.Video1 does not have an owner' \
       'The name io.github.vadim82.Panora.Video1 is owned by :1.23' \
       '/io/github/vadim82/Panora/Video: io.github.vadim82.Panora.Video1.Available ()'`,
	})
	var ready, changed int
	err := WatchGNOMEVideo(t.Context(), func() { ready++ }, func() { changed++ })
	if err == nil || ready != 1 || changed != 2 {
		t.Fatalf("observer ready=%d changes=%d exit=%v", ready, changed, err)
	}
}
