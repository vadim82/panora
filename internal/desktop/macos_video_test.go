package desktop

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMacOSVideoReadinessCoverageAndClose(t *testing.T) {
	directory := t.TempDir()
	executable := filepath.Join(directory, "renderer")
	commands := filepath.Join(directory, "commands")
	t.Setenv("PANORA_TEST_RENDERER_INPUT", commands)
	script := `#!/bin/sh
test "$1" = play-video && test "$2" = /test.mp4 || exit 1
printf '%s\n' "$3" > "$PANORA_TEST_RENDERER_INPUT"
printf 'ready\n'
od -An -v -tu1 | awk '{ for(i=1;i<=NF;i++) print $i }' >> "$PANORA_TEST_RENDERER_INPUT"
printf 'closed\n' >> "$PANORA_TEST_RENDERER_INPUT"
`
	if err := os.WriteFile(executable, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	process, err := startMacOSVideo(t.Context(), executable, "/test.mp4", 85)
	if err != nil {
		t.Fatal(err)
	}
	video := NewMacOSVideo()
	video.active = process
	t.Cleanup(video.Close)
	video.SetCoverage(80)
	video.SetCoverage(80)
	video.SetCoverage(0)
	video.Close()
	received, err := os.ReadFile(commands)
	if err != nil || string(received) != "85\n80\n0\nclosed\n" || process.running() {
		t.Fatalf("renderer did not process threshold and lifetime commands: %q; running=%t; err=%v", received, process.running(), err)
	}
}

func TestMacOSVideoRejectsMissingReadiness(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "renderer")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nread ignored\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if process, err := startMacOSVideo(ctx, executable, "/test.mp4", 85); err == nil || process != nil {
		t.Fatalf("renderer must acknowledge readiness before a dispatch succeeds: %v, %v", process, err)
	}
}
