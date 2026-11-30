//go:build darwin || linux

package menubar

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
)

func TestImageActionsUseDisplayedTarget(t *testing.T) {
	tests := []struct {
		name    string
		action  ImageAction
		failure string
		want    string
	}{
		{name: "save", action: Save, want: "Wallpaper saved."},
		{name: "duplicate", action: Save, want: "Already saved in your Save folder."},
		{name: "missing folder", action: Save, failure: "save_folder", want: "Choose a writable folder in Settings → Save folder."},
		{name: "changed settings", action: Save, failure: "config_conflict", want: "Settings changed. Check Settings → Save folder before trying again."},
		{name: "exclude", action: Exclude, want: "Excluded from future rotation."},
		{name: "stale accepted entry", action: Exclude, failure: "current_changed", want: "Wallpaper changed. Review the preview before trying again."},
		{name: "replacement service", action: Exclude, failure: "instance_changed", want: "Panora’s service changed. Reopen the menu and review the wallpaper."},
		{name: "busy", action: Exclude, failure: "busy", want: "Playback is busy. Try again when it finishes."},
		{name: "unconfirmed", action: Exclude, failure: "lost response", want: "Exclusion unconfirmed. Check History → Excluded before trying again."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var mutations, configReads atomic.Int32
			var excluded, replaced, advanced atomic.Bool
			revision := strings.Repeat("a", 64)
			status := func() control.Status {
				history := "accepted"
				if advanced.Load() {
					history = "other-entry"
				}
				state := previewStatus(history, "preview-content")
				state.Paused, state.CurrentExcluded = true, excluded.Load()
				if replaced.Load() {
					state.InstanceID = "replacement"
				}
				return state
			}
			path, _ := testSocket(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/v1/status":
					_ = json.NewEncoder(w).Encode(status())
					return
				case r.Method == http.MethodGet && r.URL.Path == "/v1/images/7/preview":
					_ = json.NewEncoder(w).Encode(playback.ImagePreview{Version: control.APIVersion,
						ImageID: 7, Available: true, ContentRevision: "preview-content",
						MIMEType: "image/png", Width: 2, Height: 1, Data: []byte("accepted thumbnail")})
					return
				case r.Method == http.MethodGet && r.URL.Path == "/v1/configuration" && tc.action == Save:
					configReads.Add(1)
					_ = json.NewEncoder(w).Encode(playback.Configuration{Version: control.APIVersion, Revision: revision})
					return
				case r.Method == http.MethodPost && r.URL.Path == "/v1/wallpapers/save" && tc.action == Save:
					var body playback.SaveWallpaperRequest
					want := playback.SaveWallpaperRequest{Instance: "observed", History: "accepted", ImageID: 7, Revision: revision}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body != want {
						t.Errorf("save target = %+v, error = %v", body, err)
					}
				case r.Method == http.MethodPost && r.URL.Path == "/v1/exclusions/current" && tc.action == Exclude:
					q := r.URL.Query()
					if len(q) != 3 || q.Get("instance") != "observed" || q.Get("history") != "accepted" || q.Get("image") != "7" {
						t.Errorf("exclude target = %v", q)
					}
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
					return
				}
				mutations.Add(1)
				if tc.failure != "" {
					switch tc.failure {
					case "lost response":
						w.WriteHeader(http.StatusBadGateway)
						return
					case "instance_changed":
						replaced.Store(true)
					case "current_changed":
						advanced.Store(true)
					}
					w.WriteHeader(http.StatusConflict)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"version": control.APIVersion, "error": control.Error{Code: tc.failure},
					})
					return
				}
				if tc.action == Exclude {
					excluded.Store(true)
					_ = json.NewEncoder(w).Encode(status())
				} else {
					_ = json.NewEncoder(w).Encode(playback.SavedWallpaper{Version: control.APIVersion,
						Path: "/saved/wallpaper.png", AlreadySaved: tc.name == "duplicate"})
				}
			})
			images := make(chan ImageRequest, 1)
			visibility, states := startMenuSession(t, path, nil, images)
			view := visibility.Set(true)
			shown := waitState(t, states, func(s State) bool { return s.View == view && len(s.Preview.Data) > 0 })
			if !shown.Save || !shown.Exclude || shown.ImageTarget != (ImageTarget{Instance: "observed", History: "accepted", ImageID: 7}) {
				t.Fatalf("expected eligible displayed target, got %+v", shown)
			}
			if mutations.Load() != 0 || configReads.Load() != 0 {
				t.Fatal("open or polling performed action traffic")
			}
			images <- ImageRequest{View: view, Action: tc.action, Target: shown.ImageTarget}
			feedback := waitState(t, states, func(s State) bool { return s.ImageFeedback == tc.want })
			if tc.name == "exclude" && (feedback.Exclude || !feedback.Save || feedback.ImageTarget != shown.ImageTarget ||
				string(feedback.Preview.Data) != string(shown.Preview.Data)) {
				t.Fatalf("exclusion failed to preserve the accepted wallpaper: %+v", feedback)
			}
			if tc.failure == "instance_changed" && (feedback.Save || feedback.Exclude) {
				t.Fatalf("replacement service allowed image actions: %+v", feedback)
			}
			if tc.name == "unconfirmed" {
				// A later ordinary poll preserves feedback and does not replay the mutation.
				waitState(t, states, func(s State) bool { return s.ImageFeedback == tc.want })
			}
			wantReads := int32(0)
			if tc.action == Save {
				wantReads = 1
			}
			if mutations.Load() != 1 || configReads.Load() != wantReads {
				t.Fatalf("got %d mutations and %d configuration reads", mutations.Load(), configReads.Load())
			}
		})
	}
}

func TestImageActionRejectsSupersededMenuTarget(t *testing.T) {
	path, _ := testSocket(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/status" {
			t.Errorf("stale request reached the socket: %s %s", r.Method, r.URL)
			return
		}
		_ = json.NewEncoder(w).Encode(previewStatus("new-entry", ""))
	})
	images := make(chan ImageRequest, 1)
	visibility, states := startMenuSession(t, path, nil, images)
	view := visibility.Set(true)
	shown := waitState(t, states, func(s State) bool { return s.View == view && s.Exclude })
	target := shown.ImageTarget
	target.History = "old-entry"
	images <- ImageRequest{View: view, Action: Exclude, Target: target}
	feedback := waitState(t, states, func(s State) bool { return s.ImageFeedback != "" })
	if feedback.ImageTarget != shown.ImageTarget || feedback.ImageFeedback != "Wallpaper changed. Review the preview before trying again." {
		t.Fatalf("stale request produced %+v", feedback)
	}
}
