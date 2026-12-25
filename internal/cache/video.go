package cache

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/vadim82/panora/internal/media"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func (c *Cache) inspectStagedContent(ctx context.Context, f *os.File, size int64, video bool, digest []byte) (media.Size, string, Preview, error) {
	if video {
		if c.options.InspectVideo != nil {
			dimensions, poster, err := c.inspectNativeVideo(ctx, f.Name(), MaxPreviewDimension)
			return media.Size{Point: dimensions, CodedSize: dimensions}, ".mp4", poster, err
		}
		dimensions, err := probeMP4(ctx, f)
		if err != nil {
			return media.Size{}, "", Preview{}, err
		}
		poster, err := mp4Poster(ctx, f, dimensions.X, dimensions.Y, MaxPreviewDimension)
		return dimensions, ".mp4", poster, err
	}
	pixels, format, err := decodeStill(ctx, f, size, nil, digest)
	if err != nil {
		return media.Size{}, "", Preview{}, err
	}
	// Stage only a bounded encoded preview alongside the full-size file.
	// Publication happens later, under mu, after the cache accepts the file.
	poster, err := stillPreview(ctx, pixels, MaxPreviewDimension)
	return media.Size{Point: pixels.Bounds().Size()}, imageExtension(format), poster, err
}

// videoPreview gives the decoder a private, seekable copy of the exact hashed bytes.
// AVFoundation opens its copy by path; FFmpeg can read the unlinked descriptor.
func (c *Cache) videoPreview(ctx context.Context, file *os.File, known Result, digest []byte, edge int) (Preview, error) {
	named := c.options.InspectVideo != nil
	snapshot, err := copyVideoSnapshot(ctx, file, known.Bytes, digest, named)
	if err != nil {
		return Preview{}, err
	}
	defer snapshot.Close()
	if named {
		defer os.Remove(snapshot.Name())
		dimensions, poster, err := c.inspectNativeVideo(ctx, snapshot.Name(), edge)
		if err == nil && dimensions != image.Pt(known.Width, known.Height) {
			return Preview{}, fmt.Errorf("MP4 dimensions differ from the cache record")
		}
		return poster, err
	}
	// Older catalog entries contain coded dimensions. Size the preview from
	// the verified video even when it has not been selected since upgrade.
	dimensions := media.Size{Point: image.Pt(known.Width, known.Height)}
	if known.LegacyVideoDimensions {
		dimensions, err = probeMP4(ctx, snapshot)
		if err != nil {
			return Preview{}, err
		}
	}
	return mp4Poster(ctx, snapshot, dimensions.X, dimensions.Y, edge)
}

func copyVideoSnapshot(ctx context.Context, file *os.File, size int64, digest []byte, named bool) (*os.File, error) {
	snapshot, err := os.CreateTemp("", "panora-video-preview-")
	if err != nil {
		return nil, err
	}
	if !named {
		if err := os.Remove(snapshot.Name()); err != nil {
			snapshot.Close()
			return nil, err
		}
	}
	if err := verifyKnownImage(ctx, io.TeeReader(file, snapshot), size, digest); err != nil {
		snapshot.Close()
		if named {
			os.Remove(snapshot.Name())
		}
		return nil, err
	}
	return snapshot, nil
}

func (c *Cache) inspectNativeVideo(ctx context.Context, path string, edge int) (image.Point, Preview, error) {
	dimensions, data, err := c.options.InspectVideo(ctx, path, edge)
	if err != nil {
		return image.Point{}, Preview{}, err
	}
	if dimensions.X < 1 || dimensions.Y < 1 || dimensions.X > MaxPixels/dimensions.Y {
		return image.Point{}, Preview{}, fmt.Errorf("invalid MP4 dimensions")
	}
	if len(data) > MaxPreviewBytes {
		return image.Point{}, Preview{}, fmt.Errorf("MP4 poster exceeded the preview limit")
	}
	poster, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || poster.Width < 1 || poster.Height < 1 || poster.Width > edge || poster.Height > edge {
		return image.Point{}, Preview{}, fmt.Errorf("MP4 did not produce a valid poster frame")
	}
	return dimensions, Preview{Width: poster.Width, Height: poster.Height, Data: data}, nil
}

func mp4Poster(ctx context.Context, file *os.File, width, height, edge int) (Preview, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	width, height = thumbnailSize(width, height, edge)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-xerror",
		"-max_alloc", "33554432", "-protocol_whitelist", "file", "-f", "mov",
		"-enable_drefs", "0", "-threads", "2", "-i", "/proc/self/fd/3",
		"-filter_threads", "1", "-map", "0:v:0", "-an", "-frames:v", "1",
		"-vf", fmt.Sprintf("scale=%d:%d,setsar=1", width, height), "-threads", "1",
		"-c:v", "png", "-f", "image2pipe", "pipe:1")
	cmd.ExtraFiles = []*os.File{file}
	cmd.WaitDelay = 250 * time.Millisecond
	output := &previewWriter{ctx: ctx}
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Preview{}, ctx.Err()
		}
		return Preview{}, fmt.Errorf("decode MP4 poster with ffmpeg: %w", err)
	}
	decoded, err := png.DecodeConfig(bytes.NewReader(output.Bytes()))
	if err != nil || decoded.Width != width || decoded.Height != height {
		return Preview{}, fmt.Errorf("MP4 did not produce a valid poster frame")
	}
	return Preview{Width: width, Height: height, Data: output.Bytes()}, nil
}

func probeMP4(ctx context.Context, f *os.File) (media.Size, error) {
	var header [12]byte
	if _, err := f.ReadAt(header[:], 0); err != nil || string(header[4:8]) != "ftyp" {
		return media.Size{}, fmt.Errorf("video must be an MP4 container")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// The input is a private staged copy. Disable external media references
	// and restrict the demuxer, protocols, allocation, output and lifetime.
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-max_alloc", "33554432",
		"-protocol_whitelist", "file", "-f", "mov", "-enable_drefs", "0",
		"-show_entries", "stream=codec_type,codec_name,width,height,sample_aspect_ratio:stream_side_data=displaymatrix:format_tags=major_brand",
		"-of", "json", "/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{f}
	cmd.WaitDelay = 250 * time.Millisecond
	output := &probeOutput{cancel: cancel}
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		return media.Size{}, fmt.Errorf("inspect MP4 with ffprobe: %w", err)
	}
	var metadata struct {
		Streams []videoStream `json:"streams"`
		Format  struct {
			Tags struct {
				Brand string `json:"major_brand"`
			} `json:"tags"`
		} `json:"format"`
	}
	if err := json.Unmarshal(output.Bytes(), &metadata); err != nil {
		return media.Size{}, fmt.Errorf("read MP4 metadata: %w", err)
	}
	if metadata.Format.Tags.Brand == "" || metadata.Format.Tags.Brand == "qt  " || len(metadata.Streams) != 1 ||
		metadata.Streams[0].Type != "video" || metadata.Streams[0].Codec != "h264" {
		return media.Size{}, fmt.Errorf("video must contain a single H.264 track without audio")
	}
	return metadata.Streams[0].displaySize()
}

type videoStream struct {
	Type     string `json:"codec_type"`
	Codec    string `json:"codec_name"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	SAR      string `json:"sample_aspect_ratio"`
	SideData []struct {
		Matrix string `json:"displaymatrix"`
	} `json:"side_data_list"`
}

func (stream videoStream) displaySize() (media.Size, error) {
	width, height := int64(stream.Width), int64(stream.Height)
	if width < 1 || height < 1 || width > MaxPixels/height {
		return media.Size{}, fmt.Errorf("invalid MP4 dimensions")
	}
	// Normalize the coded horizontal axis to square pixels before rotation.
	// FFprobe can omit SAR, or report an unspecified ratio as 0:1 or N/A.
	var subpixels media.Subpixels
	switch stream.SAR {
	case "", "N/A", "0:1", "1:1":
	default:
		num, den, _ := strings.Cut(stream.SAR, ":")
		n, errN := strconv.ParseInt(num, 10, 32)
		d, errD := strconv.ParseInt(den, 10, 32)
		if errN != nil || errD != nil || n <= 0 || d <= 0 {
			return media.Size{}, fmt.Errorf("invalid MP4 sample aspect ratio")
		}
		if width*n%d != 0 {
			subpixels = media.Subpixels{Width: width * n, Height: height * d, PerPixel: d}
		}
		width = (width*n + d/2) / d
		if width < 1 || width > MaxPixels/height {
			return media.Size{}, fmt.Errorf("invalid MP4 display dimensions")
		}
	}
	for _, data := range stream.SideData {
		if data.Matrix == "" {
			continue
		}
		swaps, err := matrixSwapsAxes(data.Matrix)
		if err != nil {
			return media.Size{}, err
		}
		if swaps {
			width, height = height, width
			subpixels.Width, subpixels.Height = subpixels.Height, subpixels.Width
		}
		break
	}
	return media.Size{Point: image.Pt(int(width), int(height)), CodedSize: image.Pt(stream.Width, stream.Height), Subpixels: subpixels}, nil
}

// FFmpeg rounds the matrix angle to the nearest degree before choosing its
// transpose filter. ffprobe's integer "rotation" truncates instead. Other
// angles rotate inside the original canvas and keep its axes.
func matrixSwapsAxes(matrix string) (bool, error) {
	var a, b, u, c, d int32
	if _, err := fmt.Sscanf(strings.TrimSpace(matrix), "00000000: %d %d %d\n00000001: %d %d", &a, &b, &u, &c, &d); err != nil {
		return false, fmt.Errorf("invalid MP4 display matrix: %w", err)
	}
	scaleX, scaleY := math.Hypot(float64(a), float64(c)), math.Hypot(float64(b), float64(d))
	if scaleX == 0 || scaleY == 0 {
		return false, nil
	}
	angle := math.Atan2(float64(b)/scaleY, float64(a)/scaleX) * 180 / math.Pi
	return math.Abs(math.Round(angle)) == 90, nil
}

type probeOutput struct {
	bytes.Buffer
	cancel context.CancelFunc
}

func (out *probeOutput) Write(data []byte) (int, error) {
	if len(data) > (16<<10)-out.Len() {
		out.cancel()
		return 0, fmt.Errorf("MP4 probe output exceeded limit")
	}
	return out.Buffer.Write(data)
}
