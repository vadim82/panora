package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/vadim82/panora/internal/localfiles"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Bound full decoding and canvas allocation independently.
const maxFitPixels = 64_000_000

const maxFitLookupSourceBytes = 128 << 20

type fitTarget struct {
	Name   string
	Width  int
	Height int
	Scale  float64
}

var errOmarchyFitLayout = errors.New("centered Fit requires exactly one unrotated monitor")

func omarchyFitTarget(ctx context.Context) (fitTarget, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	output, err := runBackendCommand(ctx, "hyprctl", "monitors", "-j")
	if err != nil {
		return fitTarget{}, fmt.Errorf("query Omarchy Fit monitor: %w", err)
	}
	return parseFitTarget([]byte(output))
}

func parseFitTarget(data []byte) (fitTarget, error) {
	geometry, err := parseHyprlandGeometry(data)
	if err != nil {
		return fitTarget{}, err
	}
	for _, monitor := range geometry.Displays {
		if monitor.Transform != 0 {
			return fitTarget{}, fmt.Errorf("%w; use --fit crop for native global behavior", errOmarchyFitLayout)
		}
	}
	if len(geometry.Displays) == 0 {
		return fitTarget{}, errors.New("Omarchy Fit requires exactly one active monitor (found 0); use --fit crop for native global behavior")
	}
	if len(geometry.Displays) > 1 {
		return fitTarget{}, fmt.Errorf("%w (found %d monitors); use --fit crop for native global behavior", errOmarchyFitLayout, len(geometry.Displays))
	}
	monitor := geometry.Displays[0]
	return fitTarget{Name: monitor.Name, Width: monitor.Width, Height: monitor.Height, Scale: monitor.Scale}, nil
}

func validateFitSize(width, height int) error {
	if width <= 0 || height <= 0 || width > maxFitPixels || height > maxFitPixels || int64(width)*int64(height) > maxFitPixels {
		return fmt.Errorf("dimensions %dx%d must be positive and at most %d pixels", width, height, maxFitPixels)
	}
	return nil
}

// fitRectangle rounds down so the complete image stays inside the canvas.
// Without enlargement, small originals keep their native pixel dimensions.
func fitRectangle(sourceWidth, sourceHeight, width, height int, upscale bool) image.Rectangle {
	w, h := sourceWidth, sourceHeight
	if upscale || w > width || h > height {
		if int64(width)*int64(h) <= int64(height)*int64(w) {
			h = max(1, int(int64(h)*int64(width)/int64(w)))
			w = width
		} else {
			w = max(1, int(int64(w)*int64(height)/int64(h)))
			h = height
		}
	}
	x, y := (width-w)/2, (height-h)/2
	return image.Rect(x, y, x+w, y+h)
}

func containedImage(ctx context.Context, source image.Image, width, height int, upscale bool) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateFitSize(width, height); err != nil {
		return nil, err
	}
	bounds := source.Bounds()
	if err := validateFitSize(bounds.Dx(), bounds.Dy()); err != nil {
		return nil, err
	}
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	rect := fitRectangle(bounds.Dx(), bounds.Dy(), width, height, upscale)
	// Over composites transparent PNGs onto the same opaque black canvas.
	draw.ApproxBiLinear.Scale(canvas, rect, source, bounds, draw.Over, nil)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return canvas, nil
}

type validatedStillKey struct{}

// WithValidatedStill identifies a playback cache selection that has already
// passed full decoding. Diagnostic inputs still require an independent decode.
func WithValidatedStill(ctx context.Context, hash string) context.Context {
	return context.WithValue(ctx, validatedStillKey{}, hash)
}

// JPEG application markers can change native interpretation (EXIF orientation,
// ICC profiles, Adobe colors). Reject any APP1–APP15 byte pair, even across
// read boundaries. A false positive only costs a normal Fit render.
type jpegMetadata struct {
	afterFF bool
	found   bool
}

func (m *jpegMetadata) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 && !m.found {
		if m.afterFF && p[0] >= 0xe1 && p[0] <= 0xef {
			m.found = true
			break
		}
		index := bytes.IndexByte(p, 0xff)
		m.afterFF = index >= 0
		if !m.afterFF {
			break
		}
		p = p[index+1:]
	}
	return n, nil
}

// Prefer an identity fit even when an older release has cached a larger PNG.
func identityFit(ctx context.Context, f *os.File, info os.FileInfo, width, height int) (bool, error) {
	header := io.NewSectionReader(f, 0, info.Size())
	config, format, err := image.DecodeConfig(fitReader{ctx, header})
	if err != nil {
		return false, fmt.Errorf("decode cached Fit header: %w", err)
	}
	if format != "jpeg" || config.ColorModel != color.YCbCrModel || config.Width != width || config.Height != height {
		return false, nil
	}
	current, err := os.Lstat(f.Name())
	if err != nil || !os.SameFile(info, current) || current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
		return false, fmt.Errorf("cached Fit source changed while preparing")
	}
	return true, ctx.Err()
}

func prepareContainedImage(ctx context.Context, path string, width, height int, upscale bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f, err := localfiles.OpenRegular(path)
	if err != nil {
		return "", fmt.Errorf("open Fit source: %w", err)
	}
	defer f.Close()
	if err := validateFitSize(width, height); err != nil {
		return "", fmt.Errorf("Fit canvas: %w", err)
	}
	dir, err := fitCacheDirectory()
	if err != nil {
		return "", err
	}
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("inspect Fit source: %w", err)
	}
	var key string
	var inputHash [sha256.Size]byte
	verified, _ := ctx.Value(validatedStillKey{}).(string)
	cachedJPEG := verified != "" && filepath.Base(path) == verified+".jpg"
	size := info.Size()
	if cachedJPEG && (size <= 0 || size > maxFitLookupSourceBytes) {
		return "", fmt.Errorf("cached Fit source size changed after validation")
	}
	if size > 0 && size <= maxFitLookupSourceBytes {
		input := io.Reader(f)
		var metadata jpegMetadata
		if cachedJPEG {
			input = io.TeeReader(f, &metadata)
		}
		inputHash, size, err = hashFitFile(ctx, input, maxFitLookupSourceBytes)
		if err != nil {
			return "", fmt.Errorf("hash Fit source: %w", err)
		}
		if cachedJPEG {
			if fmt.Sprintf("%x", inputHash) != verified {
				return "", fmt.Errorf("cached Fit source changed after validation")
			}
			if !metadata.found {
				direct, err := identityFit(ctx, f, info, width, height)
				if err != nil {
					return "", err
				}
				if direct {
					return path, nil
				}
			}
		}
		if size <= maxFitLookupSourceBytes {
			key = fitRenderKey(inputHash, width, height, upscale)
			if existing, err := reuseFitRender(ctx, dir, key); err != nil || existing != "" {
				return existing, err
			}
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return "", fmt.Errorf("rewind Fit source: %w", err)
		}
	}
	config, format, err := image.DecodeConfig(fitReader{ctx, f})
	if err != nil {
		return "", fmt.Errorf("decode Fit header: %w", err)
	}
	if format != "jpeg" && format != "png" && format != "webp" {
		return "", fmt.Errorf("Fit supports JPEG, PNG and static WebP, got %q", format)
	}
	if err := validateFitSize(config.Width, config.Height); err != nil {
		return "", fmt.Errorf("Fit source: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("rewind Fit source: %w", err)
	}
	reader := io.Reader(fitReader{ctx, f})
	decodedHash := sha256.New()
	if key != "" {
		reader = io.TeeReader(io.LimitReader(reader, size+1), decodedHash)
	}
	source, _, err := image.Decode(reader)
	if err != nil {
		return "", fmt.Errorf("decode full Fit image: %w", err)
	}
	if source.Bounds().Dx() != config.Width || source.Bounds().Dy() != config.Height {
		return "", fmt.Errorf("Fit image dimensions changed during decoding")
	}
	if key != "" {
		// The cache key must describe the bytes consumed by the decoder, including
		// the rest of the file when the decoder stops before EOF.
		if _, err := io.Copy(io.Discard, reader); err != nil {
			return "", fmt.Errorf("finish reading Fit source: %w", err)
		}
		if !bytes.Equal(decodedHash.Sum(nil), inputHash[:]) {
			return "", fmt.Errorf("Fit source changed during decoding")
		}
	}
	canvas, err := containedImage(ctx, source, width, height, upscale)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create Fit cache: %w", err)
	}
	// The name carries the lookup key and PNG digest together, so there is no
	// separate index to publish or evict. Omarchy's link may outlive Panora.
	out, err := os.CreateTemp(dir, ".fit-*.png")
	if err != nil {
		return "", fmt.Errorf("create Fit image: %w", err)
	}
	defer os.Remove(out.Name())
	defer out.Close()
	hash := sha256.New()
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(io.MultiWriter(out, hash), canvas); err != nil {
		return "", fmt.Errorf("encode Fit image: %w", err)
	}
	if err := out.Close(); err != nil {
		return "", fmt.Errorf("close Fit image: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%x.png", hash.Sum(nil))
	if key != "" {
		name = key + "-" + name
	}
	result := filepath.Join(dir, name)
	if err := os.Rename(out.Name(), result); err != nil {
		return "", fmt.Errorf("publish Fit image: %w", err)
	}
	return result, nil
}
