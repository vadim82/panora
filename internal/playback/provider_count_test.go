package playback

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
			if tp.advertised && calls != 1 || !tp.advertised && calls != 0 {
				t.Fatalf("thumbnail requests %d", calls)
			}
			if mode != "available" {
				if len(got.Samples) != 0 {
					t.Fatal("unexpected samples")
				}
				return
			}
			if len(got.Samples) != 2 || got.Samples[0] != (source.SearchSample{Title: "a", Width: 1920, Height: 1080, Thumbnail: image}) || !utf8.ValidString(got.Samples[1].Title) || got.Samples[1].Title != strings.Repeat("x", 255) {
				t.Fatalf("samples %+v", got.Samples)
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
