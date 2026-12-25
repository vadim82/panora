package main

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
	"github.com/vadim82/panora/internal/source"
)

func TestNativeProviderSuggestionCounts(t *testing.T) {
	query := control.ProviderSuggestRequest{
		ProviderID:    "fixture-images",
		SuggestParams: source.SuggestParams{Field: "tags", Prefix: "fo", Limit: 2},
	}
	for _, tc := range []struct {
		name     string
		response string
		counts   []int32
		invalid  bool
	}{
		{"legacy", `{"version":1,"values":["forest","fox"]}`, nil, false},
		{"counted", `{"version":1,"values":["forest","fox"],"counts":[123,0]}`, []int32{123, 0}, false},
		{"mismatched", `{"version":1,"values":["forest","fox"],"counts":[123]}`, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := serveFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/providers/suggest" || r.Method != http.MethodPost {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				_, _ = io.WriteString(w, tc.response)
			}))
			client := &Client{ctx: t.Context(), socket: path}
			got := client.SuggestProviderInput(query)
			if tc.invalid {
				if got.Error == "" || got.Values != nil || got.Counts != nil {
					t.Fatalf("invalid response reached UI: %+v", got)
				}
				return
			}
			if got.Error != "" || !slices.Equal(got.Values, []string{"forest", "fox"}) || !slices.Equal(got.Counts, tc.counts) {
				t.Fatalf("wrong result: %+v", got)
			}
		})
	}
}

func TestNativeProviderCount(t *testing.T) {
	socket := serveFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/providers/samples" {
			raw, _ := io.ReadAll(r.Body)
			if string(raw) != `{"sample_token":"ticket"}` {
				t.Errorf("wrong token %s", raw)
			}
			_, _ = io.WriteString(w, `{"version":1,"samples":[{"title":"Forest","width":1920,"height":1080,"thumbnail":"data:image/png;base64,AAAA"}]}`)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/providers/count" {
			t.Errorf("unexpected count endpoint %s %s", r.Method, r.URL.Path)
		}
		var query playback.ProviderCountRequest
		if err := json.NewDecoder(r.Body).Decode(&query); err != nil || query.ProviderID != "fixture-images" || string(query.Settings) != `{"query":"lake"}` {
			t.Errorf("unexpected draft %+v %v", query, err)
		}
		if query.Revision == "old" {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"version":1,"error":{"code":"config_conflict","message":"Reload settings"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"version":1,"count":123,"unknown":4,"complete":false,"sample_token":"ticket"}`)
	}))
	client := &Client{ctx: t.Context(), socket: socket}
	req := playback.ProviderCountRequest{ProviderID: "fixture-images", Revision: "current", Settings: json.RawMessage(`{"query":"lake"}`)}
	got := client.CountProviderMatches(req, "check")
	samples := client.ProviderSamples(got.SampleToken, "check").Samples
	if got.Error != "" || got.Count != 123 || got.Unknown != 4 || got.Complete || len(samples) != 1 || samples[0].Title != "Forest" || samples[0].Thumbnail != "data:image/png;base64,AAAA" {
		t.Fatalf("partial result %+v", got)
	}
	req.Revision = "old"
	if stale := client.CountProviderMatches(req, "check"); stale.Error == "" || stale.Complete {
		t.Fatalf("stale count %+v", stale)
	}
}

func TestNativeRecheckCancelsPreviousProviderCount(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	path := serveFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req playback.ProviderCountRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Revision == "first" {
			close(started)
			select {
			case <-r.Context().Done():
				close(stopped)
			case <-time.After(3 * time.Second):
				t.Error("old check still running")
			}
			return
		}
		_, _ = io.WriteString(w, `{"version":1,"count":4,"complete":true}`)
	}))
	c := &Client{ctx: t.Context(), socket: path}
	done := make(chan ProviderCountResponse, 1)
	go func() { done <- c.CountProviderMatches(playback.ProviderCountRequest{Revision: "first"}, "first") }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first check never started")
	}
	if got := c.CountProviderMatches(playback.ProviderCountRequest{Revision: "next"}, "next"); got.Count != 4 || got.Error != "" {
		t.Fatalf("new count %+v", got)
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("superseded request was not canceled")
	}
	if got := <-done; got.Error == "" {
		t.Fatal("first request succeeded")
	}
}

func TestNativeCancelProviderSamples(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	path := serveFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/v1/providers/count" {
			_, _ = io.WriteString(w, `{"version":1,"count":1,"complete":true,"sample_token":"preview"}`)
			return
		}
		close(started)
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-time.After(3 * time.Second):
			t.Error("samples still running")
		}
	}))
	c := &Client{ctx: t.Context(), socket: path}
	count := c.CountProviderMatches(playback.ProviderCountRequest{Revision: "current"}, "active")
	done := make(chan struct{})
	go func() { defer close(done); c.ProviderSamples(count.SampleToken, "active") }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no samples request")
	}
	if c.CancelProviderCount("previous") || !c.CancelProviderCount("active") {
		t.Fatal("misdirected sample cancellation")
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("sample check was not canceled")
	}
	<-done
	if got := c.ProviderSamples(count.SampleToken, "active"); len(got.Samples) != 0 {
		t.Fatal("revived canceled samples")
	}
}
