package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestGNOMEVideoReadinessAndLease(t *testing.T) {
	fakeBackendCommands(t, map[string]string{
		"gdbus": `test "$4" = org.gnome.Shell || exit 1
case "$8" in
  *.CoverageReady) echo 'Error: GDBus.Error:org.freedesktop.DBus.Error.UnknownMethod: legacy' >&2; exit 1 ;;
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

func TestGNOMECoverageNegotiationAndAcceptedLease(t *testing.T) {
	fakeBackendCommands(t, map[string]string{
		"ffmpeg": "exit 0", "ffprobe": "exit 0",
		"gdbus": `case "$8" in
  *.CoverageReady) case "$TEST_COMPATIBLE" in
      yes) ;;
      no) echo 'Error: GDBus.Error:org.freedesktop.DBus.Error.UnknownMethod: legacy' >&2; exit 1 ;;
      *) exit 1 ;;
    esac ;;
  *.Ready) ;;
  *.PlayWithCoverage)
    [ "$9" = 3 ] && [ "${10}" = 4 ] && [ "${11}" = 85 ] || exit 1
    # Read one update on the accepted lease and confirm it arrived.
    ( /bin/dd bs=1 count=1 <&4 >"$TEST_BYTE" 2>/dev/null && printf F >&4 ) >/dev/null 2>&1 & ;;
  *.Play)
    # Legacy Play interprets any byte as a stop. Record everything until EOF.
    /bin/cat <&4 >"$TEST_LEGACY" 2>/dev/null & ;;
  *) exit 1 ;;
esac
echo '(true,)'`,
	})
	path := filepath.Join(t.TempDir(), "clip.mp4")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	v := &GNOMEVideo{}
	t.Cleanup(v.Close)
	backend := GNOMEBackend{video: v}
	v.SetCoverage(85)
	t.Setenv("TEST_BYTE", filepath.Join(t.TempDir(), "update"))
	t.Setenv("TEST_COMPATIBLE", "yes")
	if cap := backend.LocalVideo(t.Context()); !cap.Available || !cap.CoveragePause {
		t.Fatalf("compatible renderer: %+v", cap)
	}
	if err := backend.SetWallpaperWithPreparation(t.Context(), t.Context(), path, DisplayOptions{}, func() error {
		// Dispatch must reuse the negotiation completed before this callback.
		t.Setenv("TEST_COMPATIBLE", "transport-error")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.SetWallpaperWithPreparation(t.Context(), t.Context(), path, DisplayOptions{}, func() error {
		t.Fatal("probe failure recorded an intent or downgraded to legacy Play")
		return nil
	}); err == nil {
		t.Fatal("missing negotiation failure")
	}
	v.SetCoverage(0)
	select {
	case <-v.observed:
	case <-time.After(2 * time.Second):
		t.Fatal("renderer did not receive the updated threshold")
	}
	if data, err := os.ReadFile(os.Getenv("TEST_BYTE")); err != nil || string(data) != "\x00" || !v.Failed(path) {
		t.Fatalf("duplex coverage lease: threshold %v, err %v, failure %v", data, err, v.Failed(path))
	}
	t.Setenv("TEST_COMPATIBLE", "no")
	t.Setenv("TEST_LEGACY", filepath.Join(t.TempDir(), "legacy"))
	if cap := backend.LocalVideo(t.Context()); !cap.Available || cap.CoveragePause {
		t.Fatalf("legacy renderer: %+v", cap)
	}
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{}); err != nil {
		t.Fatal(err)
	}
	v.SetCoverage(75)
	if err := syscall.Shutdown(int(v.lease.Fd()), syscall.SHUT_WR); err != nil {
		t.Fatal(err)
	}
	select {
	case <-v.observed:
	case <-time.After(2 * time.Second):
		t.Fatal("legacy renderer did not observe EOF")
	}
	v.Close()
	if data, err := os.ReadFile(os.Getenv("TEST_LEGACY")); err != nil || len(data) != 0 {
		t.Fatalf("legacy lease received threshold bytes: %v, err %v", data, err)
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
