package source

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	_ "golang.org/x/image/webp"
)

// Six 96 KiB thumbnails leave room for base64 and the protocol envelope.
const MaxThumbnails = 6
const maxThumbnailBytes = 96 << 10

// Thumbnailer supplies small images for an explicit draft check. Entries
// correspond to the requested IDs. An empty string means no thumbnail.
type Thumbnailer interface {
	Thumbnails(ctx context.Context, ids []string) ([]string, error)
}

type thumbnailRequest struct {
	IDs []string `json:"ids"`
}

func (r thumbnailRequest) valid() bool {
	if len(r.IDs) == 0 || len(r.IDs) > MaxThumbnails {
		return false
	}
	seen := make(map[string]bool, len(r.IDs))
	for _, id := range r.IDs {
		if id == "" || len(id) > 4096 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

type thumbnailResult struct {
	Thumbnails []string `json:"thumbnails"`
}

// Do not let an external provider supply a webview URL. Check the actual
// format and pixel bounds as well as the declared media type.
func validThumbnail(value string) bool {
	if value == "" {
		return true
	}
	header, encoded, ok := strings.Cut(value, ",")
	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(maxThumbnailBytes) {
		return false
	}
	switch header {
	case "data:image/jpeg;base64", "data:image/png;base64", "data:image/webp;base64":
	default:
		return false
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) > maxThumbnailBytes {
		return false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	return err == nil && header == "data:image/"+format+";base64" &&
		cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= 2048 && cfg.Height <= 2048
}

func (r thumbnailResult) valid(n int) bool {
	if len(r.Thumbnails) != n {
		return false
	}
	for _, value := range r.Thumbnails {
		if !validThumbnail(value) {
			return false
		}
	}
	return true
}

func (c *Client) Thumbnails(ctx context.Context, ids []string) ([]string, error) {
	req := thumbnailRequest{IDs: ids}
	if !req.valid() {
		return nil, fmt.Errorf("invalid thumbnail request")
	}
	var result thumbnailResult
	if err := c.call(ctx, "thumbnails", req, &result); err != nil {
		return nil, err
	}
	if !result.valid(len(ids)) {
		return nil, fmt.Errorf("invalid provider thumbnails")
	}
	return result.Thumbnails, nil
}
