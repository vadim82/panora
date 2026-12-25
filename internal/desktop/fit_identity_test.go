package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fast path is limited to JPEGs that have passed playback validation.
func fitSelection(t testing.TB, data []byte, ext string) (context.Context, string) {
	t.Helper()
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	path := filepath.Join(t.TempDir(), hash+ext)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return WithValidatedStill(t.Context(), hash), path
}

func TestIdentityFit(t *testing.T) {
	var encoded, alpha bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 8, 4)), nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&alpha, image.NewNRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	// APP1 containing a TIFF orientation tag (6, 90 degrees clockwise).
	exif := []byte{
		0xff, 0xe1, 0, 34, 'E', 'x', 'i', 'f', 0, 0,
		'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0,
		0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0,
	}
	data := encoded.Bytes()
	oriented := bytes.Join([][]byte{data[:2], exif, data[2:]}, nil)
	for _, tc := range []struct {
		name            string
		data            []byte
		ext             string
		width           int
		upscale, direct bool
	}{
		{"matches", data, ".jpg", 8, false, true},
		{"matches with upscale", data, ".jpg", 8, true, true},
		{"smaller", data, ".jpg", 16, true, false},
		{"larger", data, ".jpg", 4, false, false},
		{"oriented", oriented, ".jpg", 8, false, false},
		{"transparent", alpha.Bytes(), ".png", 8, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setTestCache(t, t.TempDir())
			ctx, path := fitSelection(t, tc.data, tc.ext)
			for range 2 {
				got, err := prepareContainedImage(ctx, path, tc.width, tc.width/2, tc.upscale)
				if err != nil || (got == path) != tc.direct {
					t.Fatalf("prepared %q for %q: %v", got, path, err)
				}
			}
			if tc.direct {
				got, err := prepareContainedImage(t.Context(), path, tc.width, tc.width/2, tc.upscale)
				if err != nil || got == path {
					t.Fatalf("diagnostic skipped validation: %q %v", got, err)
				}
				// A render created by an earlier version should not hide the fast path.
				got, err = prepareContainedImage(ctx, path, tc.width, tc.width/2, tc.upscale)
				if err != nil || got != path {
					t.Fatalf("reused a redundant render: %q %v", got, err)
				}
				if err := os.WriteFile(path, oriented, 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := prepareContainedImage(ctx, path, tc.width, tc.width/2, tc.upscale); err == nil {
					t.Fatal("replaced cached file accepted")
				}
			}
		})
	}
	for marker := 0xe1; marker <= 0xef; marker++ {
		var metadata jpegMetadata
		_, _ = metadata.Write([]byte{0xfe, 0xff})
		_, _ = metadata.Write([]byte{byte(marker)})
		if !metadata.found {
			t.Fatalf("missed split marker %x", marker)
		}
	}
}

func TestIdentityFitChecksLayoutBeforeDispatch(t *testing.T) {
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 8, 4)), nil); err != nil {
		t.Fatal(err)
	}
	ctx, path := fitSelection(t, encoded.Bytes(), ".jpg")
	t.Setenv("HOME", t.TempDir())
	setTestCache(t, t.TempDir())
	t.Setenv("PANORA_TEST_QUERY", filepath.Join(t.TempDir(), "query"))
	fakeBackendCommands(t, map[string]string{
		"omarchy": "exit 0",
		"hyprctl": `if test -f "$PANORA_TEST_QUERY"; then
printf '[{"name":"A","width":4,"height":8,"scale":1}]'
else
printf called > "$PANORA_TEST_QUERY"
printf '[{"name":"A","width":8,"height":4,"scale":1}]'
fi`,
	})
	err := (OmarchyBackend{}).SetWallpaperWithPreparation(ctx, ctx, path, DisplayOptions{Fit: "contain"}, func() error {
		t.Fatal("dispatched despite topology change")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "monitor changed") {
		t.Fatalf("layout change: %v", err)
	}
}

func BenchmarkIdentityFit(b *testing.B) {
	const width, height = 5120, 1440
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x / 9), G: uint8(y / 7), B: uint8((x+y)/13 + (x*y)%31), A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 90}); err != nil {
		b.Fatal(err)
	}
	verified, path := fitSelection(b, encoded.Bytes(), ".jpg")
	for _, name := range []string{"render-cold", "render-warm", "identity-cold", "identity-warm"} {
		b.Run(name, func(b *testing.B) {
			b.Setenv("HOME", b.TempDir())
			b.Setenv("XDG_CACHE_HOME", b.TempDir())
			ctx := b.Context()
			if strings.HasPrefix(name, "identity") {
				ctx = verified
			}
			cold := strings.HasSuffix(name, "cold")
			if !cold {
				if _, err := prepareContainedImage(ctx, path, width, height, false); err != nil {
					b.Fatal(err)
				}
			}
			var written int64
			b.ReportAllocs()
			for b.Loop() {
				got, err := prepareContainedImage(ctx, path, width, height, false)
				if err != nil {
					b.Fatal(err)
				}
				if cold && got != path {
					b.StopTimer()
					info, err := os.Stat(got)
					if err != nil {
						b.Fatal(err)
					}
					written = info.Size()
					if err := os.Remove(got); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				}
			}
			b.ReportMetric(float64(written), "written-B/op")
		})
	}
}
