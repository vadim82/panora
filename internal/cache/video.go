package cache

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"time"
)

func (c *Cache) inspectStagedContent(ctx context.Context, f *os.File, size int64, video bool) (image.Point, string, Preview, error) {
	if video {
		if c.options.InspectVideo != nil {
			dimensions, poster, err := c.inspectNativeVideo(ctx, f.Name(), MaxPreviewDimension)
			return dimensions, ".mp4", poster, err
		}
		dimensions, err := probeMP4(ctx, f)
		if err != nil {
			return image.Point{}, "", Preview{}, err
		}
		poster, err := mp4Poster(ctx, f, dimensions.X, dimensions.Y, MaxPreviewDimension)
		return dimensions, ".mp4", poster, err
	}
	pixels, format, err := decodeImage(ctx, f, size, nil)
	if err != nil {
		return image.Point{}, "", Preview{}, err
	}
	return pixels.Bounds().Size(), imageExtension(format), Preview{}, nil
}

// videoPreview gives the decoder a private, seekable copy of the exact hashed bytes.
// AVFoundation opens its copy by path; FFmpeg can read the unlinked descriptor.
func (c *Cache) videoPreview(ctx context.Context, file *os.File, known Result, digest []byte, edge int) (Preview, error) {
	snapshot, err := os.CreateTemp("", "panora-video-preview-")
	if err != nil {
		return Preview{}, err
	}
	defer snapshot.Close()
	if c.options.InspectVideo != nil {
		defer os.Remove(snapshot.Name())
	} else {
		if err := os.Remove(snapshot.Name()); err != nil {
			return Preview{}, err
		}
	}
	if err := verifyKnownImage(ctx, io.TeeReader(file, snapshot), known.Bytes, digest); err != nil {
		return Preview{}, err
	}
	if c.options.InspectVideo != nil {
		dimensions, poster, err := c.inspectNativeVideo(ctx, snapshot.Name(), edge)
		if err == nil && dimensions != image.Pt(known.Width, known.Height) {
			return Preview{}, fmt.Errorf("MP4 dimensions differ from the cache record")
		}
		return poster, err
	}
	return mp4Poster(ctx, snapshot, known.Width, known.Height, edge)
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
		"-enable_drefs", "0", "-threads", "2", "-noautorotate", "-i", "/proc/self/fd/3",
		"-filter_threads", "1", "-map", "0:v:0", "-an", "-frames:v", "1",
		"-vf", fmt.Sprintf("scale=%d:%d", width, height), "-threads", "1",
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

func probeMP4(ctx context.Context, f *os.File) (image.Point, error) {
	var header [12]byte
	if _, err := f.ReadAt(header[:], 0); err != nil || string(header[4:8]) != "ftyp" {
		return image.Point{}, fmt.Errorf("video must be an MP4 container")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// The input is a private staged copy. Disable external media references
	// and restrict the demuxer, protocols, allocation, output and lifetime.
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-max_alloc", "33554432",
		"-protocol_whitelist", "file", "-f", "mov", "-enable_drefs", "0",
		"-show_entries", "stream=codec_type,codec_name,width,height:format_tags=major_brand",
		"-of", "json", f.Name())
	cmd.WaitDelay = 250 * time.Millisecond
	output := &probeOutput{cancel: cancel}
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		return image.Point{}, fmt.Errorf("inspect MP4 with ffprobe: %w", err)
	}
	var media struct {
		Streams []struct {
			Type   string `json:"codec_type"`
			Codec  string `json:"codec_name"`
			Width  int    `json:"width"`
			Height int    `json:"height"`
		} `json:"streams"`
		Format struct {
			Tags struct {
				Brand string `json:"major_brand"`
			} `json:"tags"`
		} `json:"format"`
	}
	if err := json.Unmarshal(output.Bytes(), &media); err != nil {
		return image.Point{}, fmt.Errorf("read MP4 metadata: %w", err)
	}
	if media.Format.Tags.Brand == "" || media.Format.Tags.Brand == "qt  " || len(media.Streams) != 1 ||
		media.Streams[0].Type != "video" || media.Streams[0].Codec != "h264" {
		return image.Point{}, fmt.Errorf("video must contain a single H.264 track without audio")
	}
	stream := media.Streams[0]
	if stream.Width < 1 || stream.Height < 1 || stream.Width > MaxPixels/stream.Height {
		return image.Point{}, fmt.Errorf("invalid MP4 dimensions")
	}
	return image.Pt(stream.Width, stream.Height), nil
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
