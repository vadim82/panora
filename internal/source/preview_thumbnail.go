package source

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
)

type SearchSample struct {
	Title     string `json:"title"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Thumbnail string `json:"thumbnail"`
	Page      string `json:"page,omitempty"`
}

// FetchPreviewThumbnail reads a bounded image for the native webview.
// Callers validate the URL and supply a client that refuses redirects.
func FetchPreviewThumbnail(ctx context.Context, client *http.Client, raw string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", Failure("unavailable", "preview unavailable")
	}
	res, err := client.Do(req)
	if err != nil {
		return "", Failure("unavailable", "preview unavailable")
	}
	defer res.Body.Close()
	const size = 192 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, size+1))
	if err != nil || res.StatusCode != 200 || len(data) > size {
		return "", Failure("unavailable", "preview unavailable")
	}
	mime := http.DetectContentType(data)
	if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" {
		return "", Failure("unavailable", "preview format unavailable")
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}
