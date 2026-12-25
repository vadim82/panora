//go:build linux || darwin

package control

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/vadim82/panora/internal/playback"
	"github.com/vadim82/panora/internal/source"
)

type suggestFixture struct {
	testService
	providerInputService
	counts source.SuggestionCounts
}

type alphaEditorFixture struct{ testService }

func (*alphaEditorFixture) AlphaCoders(_ context.Context, query playback.AlphaRequest) (playback.AlphaResult, error) {
	if query.Action != "tags" || query.Prefix != "ne" {
		return playback.AlphaResult{}, &Error{Code: "invalid_request", Message: "unexpected Alpha Coders request"}
	}
	return playback.AlphaResult{
		Connected: true,
		Tags:      []source.AlphaTag{{ID: 17, Name: "Nebula", Total: 42}},
	}, nil
}

func TestAlphaCodersPrivateSocketRoundTrip(t *testing.T) {
	path := socketPath(t)
	serveFixture(t, path, Handler(&alphaEditorFixture{}))
	got, err := AlphaCoders(t.Context(), path, playback.AlphaRequest{Action: "tags", Prefix: "ne"})
	if err != nil || !got.Connected || !slices.Equal(got.Tags, []source.AlphaTag{{ID: 17, Name: "Nebula", Total: 42}}) {
		t.Fatalf("Alpha Coders tags=%+v err=%v", got, err)
	}
}

func (s *suggestFixture) SuggestProviderInput(_ context.Context, id string, query source.SuggestParams) (source.SuggestionResult, error) {
	if id != "fixture-images" || query.Field != "tags" || query.Limit != 10 || (query.Prefix != "fo" && query.Prefix != "") {
		return source.SuggestionResult{}, &Error{Code: "invalid_request", Message: "fixture received unexpected suggestion arguments"}
	}
	return source.SuggestionResult{Values: []string{"forest"}, Counts: s.counts}, nil
}

func TestProviderSuggestionsPrivateSocketRoundTrip(t *testing.T) {
	for name, counts := range map[string]source.SuggestionCounts{"legacy": nil, "zero": {0}, "counted": {123}} {
		t.Run(name, func(t *testing.T) {
			path := socketPath(t)
			serveFixture(t, path, Handler(&suggestFixture{counts: counts}))
			query := ProviderSuggestRequest{
				ProviderID:    "fixture-images",
				SuggestParams: source.SuggestParams{Field: "tags", Prefix: "fo", Limit: 10},
			}
			got, err := SuggestProviderInput(t.Context(), path, query)
			if err != nil || got.Version != APIVersion || !slices.Equal(got.Values, []string{"forest"}) || !slices.Equal(got.Counts, counts) {
				t.Fatalf("suggestions=%+v err=%v", got, err)
			}
			query.Prefix = " "
			if _, err := SuggestProviderInput(t.Context(), path, query); err == nil {
				t.Fatal("accepted a whitespace-only suggestion prefix")
			}
		})
	}
}

func TestPopularProviderSuggestionsRequireExplicitPrefix(t *testing.T) {
	path := socketPath(t)
	serveFixture(t, path, Handler(&suggestFixture{counts: source.SuggestionCounts{123}}))
	query := ProviderSuggestRequest{ProviderID: "fixture-images", SuggestParams: source.SuggestParams{Field: "tags", Prefix: "", Limit: 10}}
	got, err := SuggestProviderInput(t.Context(), path, query)
	if err != nil || !slices.Equal(got.Values, []string{"forest"}) || !slices.Equal(got.Counts, []int32{123}) {
		t.Fatalf("popular results=%+v err=%v", got, err)
	}
	for _, prefix := range []string{"", `,"prefix":null`, `,"prefix":1`, `,"prefix":" "`} {
		body := []byte(`{"provider_id":"fixture-images","field":"tags","limit":10` + prefix + "}")
		var result ProviderSuggestResult
		err := requestBody(t.Context(), path, http.MethodPost, providerSuggestRoute, body, &result, 8192)
		if apiErr, ok := err.(*Error); !ok || apiErr.Code != "invalid_request" {
			t.Errorf("prefix %q: got %v, want invalid_request", prefix, err)
		}
	}
}

func (*suggestFixture) CountProviderMatches(_ context.Context, req playback.ProviderCountRequest) (playback.ProviderCount, error) {
	if req.ProviderID != "fixture-images" || req.Revision != "current" || string(req.Settings) != `{"tags":["forest"]}` || req.Rules == nil || req.Rules.Ratio != "any" {
		return playback.ProviderCount{}, &Error{Code: "invalid_request", Message: "unexpected count arguments"}
	}
	return playback.ProviderCount{Count: 123, Unknown: 2, Complete: true, SampleToken: "fixture-token"}, nil
}

func (*suggestFixture) ProviderSamples(_ context.Context, token string) []source.SearchSample {
	if token != "fixture-token" {
		return nil
	}
	sample := source.SearchSample{Title: "Forest", Width: 1920, Height: 1080, Thumbnail: "data:image/png;base64," + strings.Repeat("A", 2048)}
	return []source.SearchSample{sample}
}

func TestProviderCountPrivateSocketRoundTrip(t *testing.T) {
	path := socketPath(t)
	serveFixture(t, path, Handler(&suggestFixture{}))
	req := playback.ProviderCountRequest{ProviderID: "fixture-images", Revision: "current", Settings: json.RawMessage(`{"tags":["forest"]}`), Rules: &playback.SourceImageRules{MinWidth: 1, MinHeight: 1, Ratio: "any"}}
	result, err := CountProviderMatches(t.Context(), path, req)
	if err != nil || result.Version != APIVersion || result.Count != 123 || result.Unknown != 2 || !result.Complete || result.SampleToken != "fixture-token" {
		t.Fatalf("count %+v %v", result, err)
	}
	samples, err := ProviderSamples(t.Context(), path, result.SampleToken)
	if err != nil || len(samples.Samples) != 1 || samples.Samples[0].Title != "Forest" || len(samples.Samples[0].Thumbnail) < 2048 {
		t.Fatalf("samples %+v %v", samples, err)
	}
	for _, body := range []string{
		`{"provider_id":"fixture-images","revision":"current","settings":{"tags":["forest"]},"image_rules":{"ratio":"any"},"name":"private"}`,
		`{"provider_id":"fixture-images","revision":"current","settings":null}`,
	} {
		if err := requestBody(t.Context(), path, http.MethodPost, providerCountRoute, []byte(body), &result, 1024); err == nil {
			t.Errorf("accepted invalid count request %s", body)
		}
	}
}
