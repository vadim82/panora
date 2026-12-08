package cache

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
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

func TestLegacyVideoRecordUsesDisplayDimensionsOnPreviewAndReuse(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires Linux FFmpeg")
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is unavailable")
		}
	}
	c, err := New(Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	path, err := filepath.Abs("../../testdata/video/portrait.mp4")
	if err != nil {
		t.Fatal(err)
	}
	video, err := c.MaterializeLocalVideo(t.Context(), source.Content{Kind: "local", MediaKind: "image", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	video.Width, video.Height, video.LegacyVideoDimensions = 320, 180, true
	poster, err := c.Preview(t.Context(), video)
	if err != nil || poster.Width != 180 || poster.Height != 240 {
		t.Fatalf("legacy record preview: %dx%d, %v", poster.Width, poster.Height, err)
	}
	record, err := c.Reuse(t.Context(), video)
	if err != nil || record.Width != 180 || record.Height != 240 {
		t.Fatalf("legacy record reuse: %+v, %v", record, err)
	}
}

func TestMP4RotationUsesFFmpegTransposeThreshold(t *testing.T) {
	for _, tc := range []struct {
		angle float64
		swap  bool
	}{{45, false}, {89.4, false}, {89.6, true}, {-90.4, true}, {-90.6, false}, {180, false}} {
		cosine := int32(math.Cos(tc.angle*math.Pi/180) * 65536)
		sine := int32(math.Sin(tc.angle*math.Pi/180) * 65536)
		matrix := fmt.Sprintf("\n00000000: %d %d 0\n00000001: %d %d 0\n00000002: 0 0 1073741824\n", cosine, -sine, sine, cosine)
		swap, err := matrixSwapsAxes(matrix)
		if err != nil || swap != tc.swap {
			t.Errorf("%g-degree matrix swaps axes=%t, err=%v", tc.angle, swap, err)
		}
	}
}
