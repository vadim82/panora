package playback

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/vadim82/panora/internal/source"
)

type countProvider struct {
	externalFixture
	waitOnSecond bool
	calls        int
	page         func(int, source.DiscoverParams) (source.Page, error)
}

func (p *countProvider) Describe(ctx context.Context) (source.Description, error) {
	d, err := p.externalFixture.Describe(ctx)
	d.FilterHints = []string{"min_width", "min_height", "ratio"}
	return d, err
}

func (p *countProvider) Discover(ctx context.Context, query source.DiscoverParams) (source.Page, error) {
	p.calls++
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 10*time.Second || query.Limit != 100 || string(query.Config) != `{"mode":"square"}` {
		return source.Page{}, errors.New("unexpected discovery budget or settings")
	}
	if p.waitOnSecond && p.calls == 2 {
		<-ctx.Done()
		return source.Page{}, ctx.Err()
	}
	return p.page(p.calls, query)
}

func (*countProvider) Resolve(context.Context, source.ResolveParams) (source.Resolved, error) {
	panic("count must never resolve an original")
}

func setupProviderCount(t *testing.T) (*Service, *countProvider, ProviderCountRequest) {
	t.Helper()
	s, path, backend := configurationFixture(t, localTOML(t.TempDir())+"[filters]\nmin_width=100\nmin_height=60\nratio='16:9'\n")
	p := &countProvider{}
	s.request.Providers = map[string]source.Provider{"fixture": p}
	s.request.ProviderEditors = []ProviderEditor{{ID: "fixture", Editor: &source.EditorManifest{Version: source.EditorVersion}}}
	saved := settings(t, s)
	t.Cleanup(func() {
		_, _, raw, err := ReadConfig(path)
		if err != nil || backend.calls.Load() != 0 || configRevision(raw) != saved.Revision {
			t.Error("count changed settings or desktop")
		}
	})
	return s, p, ProviderCountRequest{ProviderID: "fixture", Revision: saved.Revision, Settings: json.RawMessage(`{"mode":"square"}`)}
}

func TestProviderCountFiltersAndDeduplicates(t *testing.T) {
	s, p, req := setupProviderCount(t)
	wide := source.Candidate{ID: "wide", Dimensions: &source.Dimensions{Width: 1920, Height: 1080}}
	square := source.Candidate{ID: "square", Dimensions: &source.Dimensions{Width: 64, Height: 64}}
	p.page = func(n int, q source.DiscoverParams) (source.Page, error) {
		switch n {
		case 1:
			if !source.IsNull(q.Cursor) || q.Filter == nil || q.Filter.MinWidth != 100 || q.Filter.Ratio == nil {
				t.Fatalf("first page %+v", q)
			}
			return source.Page{Candidates: []source.Candidate{wide, square, {ID: "unknown"}, {ID: "wrong shape", Dimensions: &source.Dimensions{Width: 500, Height: 500}}}, NextCursor: json.RawMessage("2")}, nil
		case 2:
			if string(q.Cursor) != "2" {
				t.Fatalf("cursor %s", q.Cursor)
			}
			return source.Page{Candidates: []source.Candidate{wide, {ID: "unknown"}, {ID: "other", Dimensions: wide.Dimensions}}, NextCursor: json.RawMessage("null")}, nil
		default:
			return source.Page{Candidates: []source.Candidate{wide, square}, NextCursor: json.RawMessage("null")}, nil
		}
	}
	got, err := s.CountProviderMatches(t.Context(), req)
	if err != nil || !reflect.DeepEqual(got, ProviderCount{Count: 2, Unknown: 1, Complete: true}) {
		t.Fatalf("shared rules %+v %v", got, err)
	}
	req.Rules = &SourceImageRules{MinWidth: 1, MinHeight: 1, Ratio: "1:1"}
	got, err = s.CountProviderMatches(t.Context(), req)
	if err != nil || !reflect.DeepEqual(got, ProviderCount{Count: 1, Complete: true}) || p.calls != 3 {
		t.Fatalf("draft rules %+v %v", got, err)
	}
}

func TestProviderCountRejectsInvalidDraft(t *testing.T) {
	s, p, req := setupProviderCount(t)
	for _, id := range []string{"local", "omarchy", "wallhaven", "alpha-coders"} {
		invalid := req
		invalid.ProviderID = id
		_, err := s.CountProviderMatches(t.Context(), invalid)
		requireConfigError(t, err, "invalid_request")
	}
	invalid := req
	invalid.Revision = "stale"
	_, err := s.CountProviderMatches(t.Context(), invalid)
	requireConfigError(t, err, "config_conflict")
	invalid = req
	invalid.Settings = json.RawMessage(`{"mode":"wrong"}`)
	_, err = s.CountProviderMatches(t.Context(), invalid)
	requireConfigError(t, err, "invalid_settings")
	s.request.ProviderEditors = nil
	_, err = s.CountProviderMatches(t.Context(), req)
	requireConfigError(t, err, "unsupported")
	if p.calls != 0 {
		t.Fatal("invalid drafts reached discovery")
	}
}

func TestProviderCountStopsOnCycleLimitAndError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		calls int
		fail  bool
	}{
		{"cycle", 3, false}, {"page limit", 100, false}, {"error", 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p, req := setupProviderCount(t)
			p.page = func(n int, q source.DiscoverParams) (source.Page, error) {
				if tc.fail && n == 2 {
					return source.Page{}, errors.New("private provider message")
				}
				cursor := n
				if tc.name == "cycle" && n == 3 {
					cursor = 1
				}
				return source.Page{Candidates: []source.Candidate{{ID: fmt.Sprint(n)}}, NextCursor: json.RawMessage(fmt.Sprint(cursor))}, nil
			}
			got, err := s.CountProviderMatches(t.Context(), req)
			if p.calls != tc.calls {
				t.Fatalf("made %d calls", p.calls)
			}
			if tc.fail {
				requireConfigError(t, err, "unavailable")
				if !reflect.DeepEqual(got, ProviderCount{}) {
					t.Fatalf("failed count returned %+v", got)
				}
			} else if err != nil || !reflect.DeepEqual(got, ProviderCount{Unknown: tc.calls}) {
				t.Fatalf("incomplete count %+v %v", got, err)
			}
		})
	}
}

type thumbnailCountFixture struct {
	*countProvider
	advertised bool
	fetch      func(context.Context, []string) ([]string, error)
}

func (p *thumbnailCountFixture) Describe(ctx context.Context) (source.Description, error) {
	d, err := p.countProvider.Describe(ctx)
	if p.advertised {
		d.Operations = append(d.Operations, "thumbnails")
	}
	return d, err
}

func (p *thumbnailCountFixture) Thumbnails(ctx context.Context, ids []string) ([]string, error) {
	return p.fetch(ctx, ids)
}

func TestProviderCountSamples(t *testing.T) {
	for _, mode := range []string{"available", "failed", "not advertised"} {
		t.Run(mode, func(t *testing.T) {
			s, p, req := setupProviderCount(t)
			match := func(id string) source.Candidate {
				return source.Candidate{ID: id, Dimensions: &source.Dimensions{Width: 1920, Height: 1080}, Attribution: &source.Attribution{Title: id}}
			}
			p.page = func(n int, _ source.DiscoverParams) (source.Page, error) {
				if n == 1 {
					return source.Page{Candidates: []source.Candidate{
						{ID: "unknown"},
						{ID: "filtered", Dimensions: &source.Dimensions{Width: 32, Height: 32}},
						match("a"), match("b"),
					}, NextCursor: json.RawMessage("2")}, nil
				}
				long := match("c")
				long.Attribution.Title = strings.Repeat("x", 255) + "海"
				return source.Page{Candidates: []source.Candidate{match("a"), long, match("d"), match("e"), match("f"), match("g")}, NextCursor: json.RawMessage("null")}, nil
			}
			calls := 0
			const image = "data:image/png;base64,AAAA"
			tp := &thumbnailCountFixture{countProvider: p, advertised: mode != "not advertised"}
			tp.fetch = func(ctx context.Context, ids []string) ([]string, error) {
				calls++
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 4*time.Second || p.calls != 2 || !slices.Equal(ids, []string{"a", "b", "c", "d", "e", "f"}) {
					t.Fatalf("unexpected thumbnail request %v after %d discovery pages", ids, p.calls)
				}
				if mode == "failed" {
					return nil, errors.New("unavailable")
				}
				return []string{image, "", image, "", "", ""}, nil
			}
			s.request.Providers["fixture"] = tp
			got, err := s.CountProviderMatches(t.Context(), req)
			if err != nil || got.Count != 7 || got.Unknown != 1 || !got.Complete {
				t.Fatalf("count %+v %v", got, err)
			}
			if calls != 0 || tp.advertised != (got.SampleToken != "") {
				t.Fatal("count waited for thumbnails or returned the wrong preview availability")
			}
			samples := s.ProviderSamples(t.Context(), got.SampleToken)
			if len(s.ProviderSamples(t.Context(), got.SampleToken)) != 0 {
				t.Fatal("reused ticket")
			}
			if tp.advertised && calls != 1 || !tp.advertised && calls != 0 {
				t.Fatalf("thumbnail requests %d", calls)
			}
			if mode != "available" {
				if len(samples) != 0 {
					t.Fatal("unexpected samples")
				}
				return
			}
			if len(samples) != 2 || samples[0] != (source.SearchSample{Title: "a", Width: 1920, Height: 1080, Thumbnail: image}) || !utf8.ValidString(samples[1].Title) || samples[1].Title != strings.Repeat("x", 255) {
				t.Fatalf("samples %+v", samples)
			}
		})
	}
}

func TestProviderCountKeepsCompletedPagesOnScanTimeout(t *testing.T) {
	s, p, req := setupProviderCount(t)
	p.waitOnSecond = true
	p.page = func(_ int, _ source.DiscoverParams) (source.Page, error) {
		return source.Page{Candidates: []source.Candidate{{ID: "a", Dimensions: &source.Dimensions{Width: 1920, Height: 1080}}}, NextCursor: json.RawMessage("1")}, nil
	}
	got, err := s.countProviderMatches(t.Context(), req, 200*time.Millisecond)
	if err != nil || got.Complete || got.Count != 1 || p.calls != 2 {
		t.Fatalf("partial count %+v calls %d err %v", got, p.calls, err)
	}
}

func TestProviderCountSlowSamplesLeaveWorkerAvailable(t *testing.T) {
	s, _, req := setupProviderCount(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	const fixture = `import json, sys, time
r=json.load(sys.stdin)
m=r["method"]
if m=="validate":
    result={}
elif m=="describe":
    result={"id":"fixture","protocol":2,"media_kinds":["image"],"operations":["describe","validate","discover","resolve","suggest","thumbnails"]}
elif m=="discover":
    result={"next_cursor":None,"candidates":[{"id":"a","ref":"a","media_kind":"image","dimensions":{"width":1920,"height":1080}}]}
elif m=="thumbnails":
    with open("started","a") as f:
        f.write("x")
    time.sleep(3.5)
    result={"thumbnails":[""]}
elif m=="suggest":
    assert r["params"]=={"field":"tags","prefix":"fo","limit":1,"protocol":2}
    result={"values":["forest"]}
elif m=="resolve":
    assert r["params"]["id"]=="playback"
    result={"content":{"kind":"https","media_kind":"image","url":"https://example.org/image.jpg"}}
print(json.dumps({"id":r["id"],"jsonrpc":"2.0","result":result}))
`
	client := &source.Client{Directory: dir, Manifest: source.Manifest{ID: "fixture", Protocol: 2, Command: []string{python, "-c", fixture}}}
	s.request.Providers["fixture"] = client
	s.request.ProviderEditors[0].Editor.Groups = []source.EditorGroup{{Fields: []source.EditorField{{Key: "tags", Suggest: source.SuggestMethod}}}}
	check := func() string {
		start := time.Now()
		count, err := s.CountProviderMatches(t.Context(), req)
		if err != nil || count.Count != 1 || !count.Complete || count.SampleToken == "" {
			t.Fatalf("count %+v err %v", count, err)
		}
		t.Logf("count in %s", time.Since(start))
		return count.SampleToken
	}
	first := check()
	samplesCtx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan struct{})
	go func() { defer close(done); s.ProviderSamples(samplesCtx, first) }()
	started := filepath.Join(dir, "started")
	deadline := time.Now().Add(2 * time.Second)
	for {
		if b, _ := os.ReadFile(started); len(b) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sample process did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	second := check()
	if got := s.ProviderSamples(t.Context(), second); len(got) != 0 {
		t.Fatal("overlapping batch")
	}
	start := time.Now()
	got, err := s.SuggestProviderInput(t.Context(), "fixture", source.SuggestParams{Field: "tags", Prefix: "fo", Limit: 1})
	if err != nil || !slices.Equal(got.Values, []string{"forest"}) {
		t.Fatalf("suggestion %+v err %v", got, err)
	}
	t.Logf("suggestion in %s", time.Since(start))
	start = time.Now()
	if _, err = client.Resolve(t.Context(), source.ResolveParams{ID: "playback", Config: req.Settings, Ref: json.RawMessage(`"playback"`)}); err != nil {
		t.Fatal(err)
	}
	t.Logf("playback resolve in %s", time.Since(start))
	select {
	case <-done:
		t.Fatal("other operations blocked on thumbnails")
	default:
	}
	if b, err := os.ReadFile(started); err != nil || string(b) != "x" {
		t.Fatal("expected exactly one thumbnail worker")
	}
	stop()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("sample process ignored cancellation")
	}
}

func TestDraftSampleQueueBounds(t *testing.T) {
	var q draftSampleQueue
	token := q.offer(nil, nil)
	for range len(q.batches) {
		q.offer(nil, nil)
	}
	if q.take(token).token != "" {
		t.Error("old batch survived eviction")
	}
	s, _, _ := setupProviderCount(t)
	s.draftSamples.batches[0] = draftBatch{token: "expired", expires: time.Now().Add(-time.Minute)}
	if got := s.ProviderSamples(t.Context(), "expired"); len(got) != 0 {
		t.Error("expired token used")
	}
}
