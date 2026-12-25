package source

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
)

func thumbnailPNG(t *testing.T, width int) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, width, 1))); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestThumbnailLimits(t *testing.T) {
	good := thumbnailPNG(t, 128)
	if !validThumbnail(good) || !validThumbnail("") {
		t.Fatal("rejected a valid thumbnail or missing image")
	}
	for _, bad := range []string{
		"https://example.com/image.png", "file:///original.jpg", "data:image/svg+xml;base64,PHN2Zz4=",
		"data:image/png;base64,AA==", strings.Replace(good, "png", "webp", 1), thumbnailPNG(t, 2049),
		good + strings.Repeat("A", base64.StdEncoding.EncodedLen(maxThumbnailBytes)),
	} {
		if validThumbnail(bad) {
			t.Error("accepted an invalid thumbnail")
		}
	}
	for _, ids := range [][]string{nil, {""}, {"same", "same"}, {strings.Repeat("x", 4097)}, {"1", "2", "3", "4", "5", "6", "7"}} {
		if (thumbnailRequest{IDs: ids}).valid() {
			t.Error("accepted invalid IDs")
		}
	}
}

type rpcThumbnails struct {
	rpcProvider
	values []string
}

func (p *rpcThumbnails) Thumbnails(context.Context, []string) ([]string, error) { return p.values, nil }

func TestThumbnailRPC(t *testing.T) {
	p := &rpcThumbnails{values: []string{"", thumbnailPNG(t, 64)}}
	for _, tc := range []struct {
		params string
		code   int
	}{
		{`"ids":["one","two"]`, 0},
		{`"ids":["one"]`, -32603},
		{`"ids":["one","one"]`, -32602},
		{`"ids":["one","two"],"url":"anything"`, -32602},
	} {
		var result Response
		raw := serveRPC(t, p, `{"jsonrpc":"2.0","id":1,"method":"thumbnails","params":{"protocol":2,`+tc.params+`}}`)
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		if tc.code == 0 {
			var got thumbnailResult
			if result.Error != nil || json.Unmarshal(result.Result, &got) != nil || !slices.Equal(got.Thumbnails, p.values) {
				t.Fatalf("unexpected thumbnail reply %s", raw)
			}
		} else if result.Error == nil || result.Error.Code != tc.code {
			t.Fatalf("expected %d, got %s", tc.code, raw)
		}
	}
}

func TestThumbnailClientChecksResponse(t *testing.T) {
	for _, value := range []string{thumbnailPNG(t, 64), "https://example.org/example.jpg"} {
		client := pythonClient(t, fmt.Sprintf(`import json, sys
r = json.load(sys.stdin)
assert r["method"] == "thumbnails" and r["params"] == {"protocol":2, "ids":["one","two"]}
print(json.dumps({"id":r["id"],"jsonrpc":"2.0","result":{"thumbnails":[%q,""]}}))
`, value))
		got, err := client.Thumbnails(t.Context(), []string{"one", "two"})
		if strings.HasPrefix(value, "https:") {
			if err == nil || got != nil {
				t.Fatal("passed an external URL to the caller")
			}
		} else if err != nil || !slices.Equal(got, []string{value, ""}) {
			t.Fatalf("thumbnail response %v", err)
		}
	}
}
