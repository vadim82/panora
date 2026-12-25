package ultrawide

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/source"
)

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{"Etag": {`"v1"`}}, Body: io.NopCloser(strings.NewReader(body))}
}

func fixture(n int) string {
	var rows []string
	for i := range n {
		rows = append(rows, fmt.Sprintf(`{"title":"Lake %04d","author":"Sam","keywords":["night","sky","sky"],"description":"Mountains","resolution":"5120x1440","ai":%t,"ai_probable":%t,"full":"images/5120x1440/%d.jpg","thumb":"thumbs/5120x1440/%d.webp"}`, i, i == 0, i == 1, i, i))
	}
	return "[" + strings.Join(rows, ",") + "]"
}

type storage struct{ data []byte }

func (s *storage) LoadUltrawide(context.Context) ([]byte, error) { return s.data, nil }

func (s *storage) SaveUltrawide(_ context.Context, b []byte) error { s.data = b; return nil }

func allow(source.Dimensions) bool { return true }

func TestCatalog(t *testing.T) {
	ctx := t.Context()
	store := &storage{}
	p := New()
	if err := p.Restore(ctx, store); err != nil {
		t.Fatal(err)
	}
	calls := 0
	p.client.Transport = transport(func(req *http.Request) *http.Response {
		calls++
		if req.URL.String() != Gallery+"wallpapers.json" {
			t.Fatalf("unexpected image request %v", req.URL)
		}
		if calls == 1 {
			return response(200, fixture(28))
		}
		if req.Header.Get("If-None-Match") != `"v1"` {
			t.Fatal("missing validator")
		}
		if calls == 2 {
			return response(304, "")
		}
		if calls == 3 {
			return response(200, fixture(29))
		}
		return response(200, "[]")
	})
	if err := p.Refresh(ctx, false); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		raw   string
		total int
	}{
		{`{}`, 27}, {`{"ai":"strict"}`, 26}, {`{"ai":"all"}`, 28},
		{`{"query":"sam MOUNTAINS","tags":["sky","desert"]}`, 27},
		{`{"tags":["sky","desert"],"match":"all"}`, 0}, {`{"tags":["NIGHT","sky"],"match":"all"}`, 27},
	} {
		r, err := p.Check(ctx, json.RawMessage(q.raw), "", 0, nil, allow)
		if err != nil || r.Total != q.total || len(r.Entries) != min(q.total, 24) {
			t.Fatalf("%s: %d %v", q.raw, r.Total, err)
		}
	}
	prefix := "s"
	tags, err := p.Check(ctx, json.RawMessage(`{"tags":["desert"]}`), "", 0, &prefix, allow)
	if err != nil || len(tags.Tags) != 1 || tags.Tags[0].Count != 27 {
		t.Fatalf("tags: %+v %v", tags, err)
	}
	q := source.DiscoverParams{Config: json.RawMessage(`{"sort":"title"}`), Limit: 10}
	first, err := p.Discover(ctx, q)
	if err != nil || len(first.Candidates) != 10 {
		t.Fatal(err)
	}
	c := first.Candidates[0]
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	resolved, err := p.Resolve(ctx, source.ResolveParams{ID: c.ID, Ref: c.Ref})
	if err != nil || resolved.Content.URL != rawBase+"images/5120x1440/1.jpg" {
		t.Fatalf("resolve %+v %v", resolved, err)
	}
	q.Cursor = first.NextCursor
	old := p.Status().Revision
	if err = p.Refresh(ctx, false); err != nil || calls != 1 {
		t.Fatal("warm refresh fetched data")
	}
	if err = p.Refresh(ctx, true); err != nil || p.Status().Revision != old {
		t.Fatal("304 lost snapshot")
	}
	second, err := p.Discover(ctx, q)
	if err != nil || second.Candidates[0].ID == c.ID {
		t.Fatal("bad second page")
	}
	if err = p.Refresh(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Discover(ctx, q); err == nil {
		t.Fatal("stale cursor accepted")
	}
	q.Cursor = nil
	changed, err := p.Discover(ctx, q)
	if err != nil || changed.Candidates[0].ID != c.ID {
		t.Fatal("identity changed")
	}
	if err = p.Refresh(ctx, true); err == nil {
		t.Fatal("empty catalog accepted")
	}
	reopened := New()
	if err = reopened.Restore(ctx, store); err != nil {
		t.Fatal(err)
	}
	if reopened.Status() != p.Status() || reopened.Status().Retry == 0 || len(reopened.read().idx.items) != 29 {
		t.Fatal("failed refresh damaged stored catalog")
	}
}

func TestRejectInvalidManifest(t *testing.T) {
	for _, bad := range []string{"images/5120x1440/..", "images/5120x1440/%2f.jpg", "https://example.org/image.jpg", "images/5120x1440/x.jpg?x=1"} {
		if _, err := build(t.Context(), []byte(strings.ReplaceAll(fixture(1), "images/5120x1440/0.jpg", bad))); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestConcurrentRefreshAndRetry(t *testing.T) {
	p := New()
	var calls atomic.Int32
	p.client.Transport = transport(func(*http.Request) *http.Response {
		calls.Add(1)
		r := response(429, "")
		r.Header.Set("Retry-After", "300")
		return r
	})
	var group sync.WaitGroup
	for range 10 {
		group.Go(func() {
			if p.Refresh(t.Context(), true) == nil {
				t.Error("expected retry")
			}
		})
	}
	group.Wait()
	if calls.Load() != 1 || p.Status().Retry < time.Now().Unix()+298 {
		t.Fatal("ignored shared retry")
	}
}

func TestLargeCatalog(t *testing.T) {
	p := New()
	body := fixture(7000)
	p.client.Transport = transport(func(*http.Request) *http.Response { return response(200, body) })
	start := time.Now()
	if err := p.Refresh(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	cold := time.Since(start)
	start = time.Now()
	q := source.DiscoverParams{Config: json.RawMessage(`{"tags":["sky"]}`), Limit: 100}
	count := 0
	for {
		page, err := p.Discover(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		count += len(page.Candidates)
		if source.IsNull(page.NextCursor) {
			break
		}
		q.Cursor = page.NextCursor
	}
	if count != 6999 {
		t.Fatal(count)
	}
	t.Logf("7000 records: cold index %s, warm discovery %s", cold, time.Since(start))
}

func TestThumbnailUsesOnlyIndexedPreview(t *testing.T) {
	ctx := t.Context()
	p := New()
	calls := 0
	p.client.Transport = transport(func(r *http.Request) *http.Response {
		calls++
		switch r.URL.String() {
		case Gallery + "wallpapers.json":
			return response(200, fixture(2))
		case rawBase + "thumbs/5120x1440/1.webp":
			data, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
			if err != nil {
				t.Fatal(err)
			}
			return response(200, string(data))
		default:
			t.Fatalf("unexpected request %s", r.URL)
			return nil
		}
	})
	if err := p.Refresh(ctx, true); err != nil {
		t.Fatal(err)
	}
	result, err := p.Check(ctx, json.RawMessage("{}"), "", 0, nil, allow)
	if err != nil || len(result.Entries) != 1 {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := p.Thumbnail(ctx, result.Entries[0].ID, result.Snapshot); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Thumbnail(ctx, "https://example.com", result.Snapshot); err == nil || calls != 2 {
		t.Fatal("invalid preview request or missed cache")
	}
}
