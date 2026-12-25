package ultrawide

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/webp"

	"github.com/vadim82/panora/internal/source"
)

type Store = source.UltrawideStore
type State = source.UltrawideState
type snapshot struct {
	State
	ETag, Modified string
	Data           json.RawMessage
	idx            *index
}

// A shared catalog fetch publishes either a complete index or the preceding snapshot.
type flight struct {
	done chan struct{}
	err  error
}

type Provider struct {
	client   *http.Client
	store    Store
	slots    chan struct{}
	mu       sync.RWMutex
	current  snapshot
	active   *flight
	previews map[string]string
}

func New() *Provider {
	return &Provider{
		client:   &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		slots:    make(chan struct{}, 4),
		previews: make(map[string]string),
	}
}

func (p *Provider) Restore(ctx context.Context, store Store) error {
	p.store = store
	data, err := store.LoadUltrawide(ctx)
	if err != nil || len(data) == 0 {
		return err
	}
	var snap snapshot
	if json.Unmarshal(data, &snap) != nil {
		return errors.New("invalid stored Ultrawide catalog")
	}
	if len(snap.Data) > 0 && !source.IsNull(snap.Data) {
		snap.idx, err = build(ctx, snap.Data)
		if err != nil {
			return err
		}
		snap.Revision = snap.idx.revision
	} else {
		snap.Revision = ""
		snap.Checked = 0
	}
	p.current = snap
	return nil
}

func (p *Provider) read() snapshot { p.mu.RLock(); defer p.mu.RUnlock(); return p.current }

func (p *Provider) Status() State { return p.read().State }

func (p *Provider) Refresh(ctx context.Context, force bool) error {
	p.mu.Lock()
	if f := p.active; f != nil {
		p.mu.Unlock()
		select {
		case <-f.done:
			return f.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	old := p.current
	if time.Now().Unix() < old.Retry {
		p.mu.Unlock()
		return source.Failure("rate_limited", "Ultrawide catalog is waiting to retry")
	}
	if !force && old.idx != nil && time.Now().Unix() < old.Checked+86400 {
		p.mu.Unlock()
		return nil
	}
	f := &flight{done: make(chan struct{})}
	p.active = f
	p.mu.Unlock()
	next, err := p.fetch(ctx, old)
	if err != nil {
		next = old
		delay := int64(60)
		var failure *source.Error
		if errors.As(err, &failure) && failure.RetryAfterSeconds != nil {
			delay = max(delay, *failure.RetryAfterSeconds)
		}
		next.Retry = time.Now().Unix() + delay
	}
	if p.store != nil {
		// Preserve compact JSON bytes (including ampersands in titles) across restarts.
		var buf bytes.Buffer
		encoder := json.NewEncoder(&buf)
		encoder.SetEscapeHTML(false)
		saveErr := encoder.Encode(next)
		if saveErr == nil {
			saveErr = p.store.SaveUltrawide(ctx, buf.Bytes())
		}
		if saveErr != nil {
			next = old
			next.Retry = time.Now().Unix() + 60
			err = source.Failure("unavailable", "Could not store the Ultrawide catalog")
		}
	}
	p.mu.Lock()
	if next.Revision != old.Revision {
		clear(p.previews)
	}
	p.current = next
	f.err = err
	p.active = nil
	close(f.done)
	p.mu.Unlock()
	return err
}

func (p *Provider) fetch(ctx context.Context, s snapshot) (snapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, Gallery+"wallpapers.json", nil)
	if err != nil {
		return s, err
	}
	if s.ETag != "" {
		req.Header.Set("If-None-Match", s.ETag)
	} else if s.Modified != "" {
		req.Header.Set("If-Modified-Since", s.Modified)
	}
	res, err := p.client.Do(req)
	if err != nil {
		return s, source.Failure("unavailable", "Could not reach Ultrawide Wallpapers")
	}
	defer res.Body.Close()
	s.Checked = time.Now().Unix()
	s.Retry = 0
	if res.StatusCode == 304 && s.idx != nil {
		return s, nil
	}
	if res.StatusCode != 200 {
		failure := source.Failure("unavailable", "Ultrawide catalog unavailable")
		if res.StatusCode == 429 {
			failure.Code = "rate_limited"
		}
		failure.RetryAfterSeconds = source.RetryAfter(res.Header.Get("Retry-After"), time.Now())
		return s, failure
	}
	const limit = 16 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit {
		return s, source.Failure("unavailable", "Ultrawide catalog incomplete or too large")
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) != nil {
		return s, source.Failure("unavailable", "Malformed Ultrawide catalog")
	}
	s.ETag = res.Header.Get("ETag")
	s.Modified = res.Header.Get("Last-Modified")
	if !bytes.Equal(compact.Bytes(), s.Data) {
		idx, err := build(ctx, compact.Bytes())
		if err != nil {
			return s, err
		}
		s.Data = compact.Bytes()
		s.idx = idx
		s.Changed = s.Checked
		s.Revision = idx.revision
	}
	return s, nil
}

func (p *Provider) Describe(context.Context) (source.Description, error) {
	return source.Description{Protocol: source.Protocol, ID: source.UltrawideID, Name: "Ultrawide Wallpapers", MediaKinds: []string{"image"}, ContentKinds: []string{"https"}, Operations: []string{"describe", "validate", "discover", "resolve"}, FilterHints: []string{"min_width", "min_height", "exact_resolutions", "ratio_range"}}, nil
}

func (p *Provider) Validate(_ context.Context, raw json.RawMessage) error {
	_, err := parse(raw)
	return err
}

func (x *item) candidate() source.Candidate {
	ref, _ := json.Marshal(x.ID)
	return source.Candidate{ID: x.ID, Ref: ref, MediaKind: "image", Dimensions: &x.size, Attribution: &source.Attribution{Title: x.Title, Author: x.Author, PageURL: Gallery}}
}

func (p *Provider) Resolve(_ context.Context, q source.ResolveParams) (source.Resolved, error) {
	var id string
	idx := p.read().idx
	if json.Unmarshal(q.Ref, &id) != nil || q.ID != id || idx == nil || idx.items[id] == nil {
		return source.Resolved{}, source.Failure("not_found", "Wallpaper unavailable")
	}
	x := idx.items[id]
	c := x.candidate()
	return source.Resolved{Content: source.Content{Kind: "https", MediaKind: "image", URL: x.full}, Dimensions: c.Dimensions, Attribution: c.Attribution}, nil
}

func (p *Provider) Thumbnail(ctx context.Context, id, revision string) (string, error) {
	p.mu.RLock()
	idx := p.current.idx
	cached := p.previews[id]
	p.mu.RUnlock()
	if idx == nil || revision != idx.revision || idx.items[id] == nil {
		return "", source.Failure("not_found", "Check results again")
	}
	if cached != "" {
		return cached, nil
	}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	data, err := source.FetchPreviewThumbnail(ctx, p.client, idx.items[id].thumb)
	if err != nil {
		return "", err
	}
	raw := strings.TrimPrefix(data, "data:image/webp;base64,")
	cfg, err := webp.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(raw)))
	if err != nil || cfg.Width > 1024 || cfg.Height > 1024 {
		return "", source.Failure("unavailable", "Invalid preview")
	}
	p.mu.Lock()
	if p.current.idx == idx {
		// Limit retained previews to two pages, each bounded by FetchPreviewThumbnail.
		if len(p.previews) >= 48 {
			clear(p.previews)
		}
		p.previews[id] = data
	}
	p.mu.Unlock()
	return data, nil
}

type cursor struct {
	Key    string
	Offset int
}

func (p *Provider) Discover(ctx context.Context, q source.DiscoverParams) (source.Page, error) {
	var page source.Page
	s, err := parse(q.Config)
	if err != nil {
		return page, err
	}
	if q.Limit < 1 || q.Limit > source.MaxPageSize {
		return page, source.Failure("invalid_settings", "Invalid page size")
	}
	idx := p.read().idx
	if idx == nil {
		return page, source.Failure("unavailable", "Load the Ultrawide catalog first")
	}
	raw, _ := json.Marshal([]any{idx.revision, s, q.Filter})
	key := digest(raw)
	var c cursor
	if len(q.Cursor) > 0 && !source.IsNull(q.Cursor) {
		if source.Decode(q.Cursor, &c) != nil || c.Key != key || c.Offset <= 0 || c.Offset >= len(idx.items) {
			return page, source.Failure("invalid_cursor", "Restart Ultrawide discovery")
		}
	}
	r, err := idx.search(ctx, s, c.Offset, q.Limit, nil, func(d source.Dimensions) bool {
		f := q.Filter
		if f == nil {
			return true
		}
		if d.Width < f.MinWidth || d.Height < f.MinHeight {
			return false
		}
		ratio := float64(d.Width) / float64(d.Height)
		if f.RatioRange != nil && (ratio < f.RatioRange.Min || ratio > f.RatioRange.Max) {
			return false
		}
		for _, v := range f.ExactResolutions {
			if v == fmt.Sprintf("%dx%d", d.Width, d.Height) {
				return true
			}
		}
		return len(f.ExactResolutions) == 0
	}, false)
	if err != nil {
		return page, err
	}
	page.Candidates = []source.Candidate{}
	page.NextCursor = json.RawMessage("null")
	for _, e := range r.Entries {
		page.Candidates = append(page.Candidates, idx.items[e.ID].candidate())
	}
	if r.Total > c.Offset+q.Limit {
		page.NextCursor, _ = json.Marshal(cursor{key, c.Offset + q.Limit})
	}
	return page, nil
}

func (p *Provider) Check(ctx context.Context, raw json.RawMessage, revision string, offset int, prefix *string, allow func(source.Dimensions) bool) (Results, error) {
	s, err := parse(raw)
	if err != nil {
		return Results{}, err
	}
	idx := p.read().idx
	if idx == nil || offset < 0 || offset > len(idx.items) || offset > 0 && revision != idx.revision {
		return Results{}, source.Failure("invalid_cursor", "Catalog changed. Check results again.")
	}
	return idx.search(ctx, s, offset, 24, prefix, allow, true)
}
