package cache

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/source"
)

func TestLocalMP4PosterSurvivesCacheRestartAndRejectsChangedBytes(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("video playback is supported on Omarchy")
	}
	for _, executable := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(executable); err != nil {
			t.Skip(executable + " is unavailable")
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	original := filepath.Join(t.TempDir(), "test.mp4")
	// Keep the default MP4 layout, with its index after the video bytes.
	command := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi",
		"-i", "testsrc2=size=640x360:rate=24", "-frames:v", "2", "-threads", "1",
		"-c:v", "libx264", original)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("make video fixture: %v: %s", err, output)
	}
	options := Options{Dir: t.TempDir()}
	c, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	input := source.Content{Kind: "local", MediaKind: "image", Path: original}
	if _, err := c.Materialize(ctx, input); err == nil {
		t.Fatal("the still-image path accepted video")
	}
	video, err := c.MaterializeLocalVideo(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(video.Path) != ".mp4" || video.Width != 640 || video.Height != 360 {
		t.Fatalf("unexpected video record: %+v", video)
	}
	warm, err := c.Preview(ctx, video)
	if err != nil || warm.Width != 512 || warm.Height != 288 {
		t.Fatalf("unexpected warm poster %dx%d: %v", warm.Width, warm.Height, err)
	}
	c.Close()
	reopened, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	cold, err := reopened.Preview(ctx, video)
	if err != nil || !bytes.Equal(warm.Data, cold.Data) {
		t.Fatalf("poster from retained video differs: %v", err)
	}
	if err := os.WriteFile(video.Path, make([]byte, video.Bytes), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Preview(ctx, video); !errors.Is(err, ErrPreviewUnavailable) {
		t.Fatalf("poster after content changed: %v", err)
	}
}
