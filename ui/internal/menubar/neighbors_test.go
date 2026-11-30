//go:build darwin || linux

package menubar

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
)

func emitThumbnail(w http.ResponseWriter, image int64, content string) {
	_ = json.NewEncoder(w).Encode(playback.ImagePreview{
		Version: control.APIVersion, ImageID: image, Available: true, ContentRevision: content,
		MIMEType: "image/png", Width: 2, Height: 1, Data: []byte(content),
	})
}

func TestNeighborsKeepNavigationWhenCacheIsMissing(t *testing.T) {
	var calls, moves atomic.Int32
	var advanced atomic.Bool
	status := func() control.Status {
		value := previewStatus("current", "center")
		if advanced.Load() {
			value.Current.ID, value.Current.ImageID, value.CurrentPreviewContent = "previous", 6, ""
		} else {
			value.HistoryCursor = 1
			value.PreviousHistory = &playback.HistoryReference{ID: "previous", ImageID: 6, ContentRevision: "missing"}
			value.ForwardHistory = &playback.HistoryReference{ID: "forward", ImageID: 9, ContentRevision: "forward-content"}
			value.PreparedNextImageID, value.PreparedNextPreviewContent = 8, "prepared"
		}
		return value
	}
	path, _ := testSocket(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/status":
			_ = json.NewEncoder(w).Encode(status())
		case "/v1/images/7/preview":
			calls.Add(1)
			emitThumbnail(w, 7, "center")
		case "/v1/images/6/preview":
			calls.Add(1)
			if r.URL.Query().Get("history") != "previous" {
				t.Errorf("expected a history-scoped request, got %s", r.URL)
			}
			_ = json.NewEncoder(w).Encode(playback.ImagePreview{Version: control.APIVersion, ImageID: 6})
		case "/v1/images/8/preview":
			calls.Add(1)
			if r.URL.RawQuery != "" {
				t.Errorf("expected the prepared preview route, got %s", r.URL)
			}
			emitThumbnail(w, 8, "prepared")
		case "/v1/actions/previous/for-instance":
			if r.Method != http.MethodPost || r.URL.Query().Get("instance") != "observed" {
				t.Errorf("expected an ordinary instance-bound Previous, got %s %s", r.Method, r.URL)
			}
			moves.Add(1)
			advanced.Store(true)
			_ = json.NewEncoder(w).Encode(status())
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	actions := make(chan Action, 1)
	visibility, states := startPreviewSession(t, path, actions)
	for range 2 {
		waitState(t, states, func(s State) bool { return s.View == 0 })
	}
	if calls.Load() != 0 {
		t.Fatalf("closed polling made %d preview reads", calls.Load())
	}
	view := visibility.Set(true)
	before := waitState(t, states, func(s State) bool {
		return s.View == view && len(s.Preview.Data) != 0 && len(s.NextThumbnail) != 0
	})
	if !before.Previous || !before.Next || len(before.PreviousThumbnail) != 0 || string(before.NextThumbnail) != "prepared" {
		t.Fatalf("unexpected preview state: %+v", before)
	}
	actions <- Previous
	after := waitState(t, states, func(s State) bool { return s.View == view && s.Next && !s.Previous })
	if moves.Load() != 1 || len(after.NextThumbnail) != 0 || len(after.PreviousThumbnail) != 0 ||
		len(after.Preview.Data) != 0 || after.Preview.Placeholder != "Preview unavailable" {
		t.Fatalf("unexpected state after %d navigation actions: %+v", moves.Load(), after)
	}
}

func TestNeighborsDiscardInFlightPreparedSelection(t *testing.T) {
	var changed atomic.Bool
	started, release := make(chan struct{}), make(chan struct{})
	path, _ := testSocket(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/status":
			status := previewStatus("current", "center")
			status.PreparedNextImageID, status.PreparedNextPreviewContent, status.PreparedNextRevision = 8, "old", 1
			if changed.Load() {
				status.PreparedNextImageID, status.PreparedNextPreviewContent, status.PreparedNextRevision = 0, "", 2
				status.ForwardHistory = &playback.HistoryReference{ID: "forward", ImageID: 9, ContentRevision: "forward-content"}
			}
			_ = json.NewEncoder(w).Encode(status)
		case "/v1/images/7/preview":
			emitThumbnail(w, 7, "center")
		case "/v1/images/8/preview":
			close(started)
			select {
			case <-release:
				emitThumbnail(w, 8, "old")
			case <-r.Context().Done():
			}
		case "/v1/images/9/preview":
			if r.URL.Query().Get("history") != "forward" {
				t.Errorf("expected forward history route, got %s", r.URL)
			}
			emitThumbnail(w, 9, "forward-content")
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	visibility, states := startPreviewSession(t, path, nil)
	view := visibility.Set(true)
	await(t, started, "prepared preview request")
	changed.Store(true)
	close(release)
	got := waitState(t, states, func(s State) bool { return s.View == view && len(s.NextThumbnail) != 0 })
	if string(got.NextThumbnail) != "forward-content" {
		t.Fatalf("published stale Next thumbnail %q", got.NextThumbnail)
	}
}
