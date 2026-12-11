//go:build darwin || linux

package menubar

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
	"github.com/vadim82/panora/internal/source"
)

func previewStatus(history, revision string) control.Status {
	return control.Status{
		Version: control.APIVersion, InstanceID: "observed",
		Current: &playback.Entry{ID: history, ImageID: 7}, CurrentPreviewContent: revision,
		CurrentImage: &playback.CurrentImage{SourceName: "Test stills", Dimensions: &source.Dimensions{Width: 1920, Height: 1080}},
	}
}

func waitState(t *testing.T, states <-chan State, match func(State) bool) State {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case state, open := <-states:
			if !open {
				t.Fatal("menu exited before the expected state")
			}
			if match(state) {
				return state
			}
		case <-timeout:
			t.Fatal("waiting for a matching menu state")
		}
	}
}

func TestPreviewOnlyReadsWhileOpenAndDiscardsDismissedReads(t *testing.T) {
	var previews atomic.Int32
	previewStarted, dismissed := make(chan struct{}), make(chan struct{})
	path, _ := testSocket(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("visibility sent a mutation %s %s", r.Method, r.URL)
		}
		switch r.URL.Path {
		case "/v1/status":
			_ = json.NewEncoder(w).Encode(previewStatus("accepted", "revision"))
		case "/v1/images/7/preview":
			if previews.Add(1) == 1 {
				close(previewStarted)
				<-r.Context().Done()
				close(dismissed)
				return
			}
			_ = json.NewEncoder(w).Encode(playback.ImagePreview{Version: control.APIVersion,
				ImageID: 7, Available: true, ContentRevision: "revision", MIMEType: "image/png",
				Width: 2, Height: 1, Data: []byte("reopened thumbnail")})
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	visibility, states := startPreviewSession(t, path, nil)
	for range 2 {
		if got := waitState(t, states, func(s State) bool { return s.View == 0 }); len(got.Preview.Data) != 0 {
			t.Fatal("closed menu published a thumbnail")
		}
	}
	if got := previews.Load(); got != 0 {
		t.Fatalf("closed polling read %d thumbnails", got)
	}
	visibility.Set(true)
	await(t, previewStarted, "open preview request")
	closed := visibility.Set(false)
	// Wait for the close to cancel the pending cache read.
	await(t, dismissed, "thumbnail cancellation on dismissal")
	if got := waitState(t, states, func(s State) bool { return s.View == closed }); len(got.Preview.Data) != 0 {
		t.Fatal("dismissal retained a thumbnail")
	}
	opened := visibility.Set(true)
	got := waitState(t, states, func(s State) bool { return s.View == opened && len(s.Preview.Data) != 0 })
	if string(got.Preview.Data) != "reopened thumbnail" || got.Preview.Source != "Test stills" ||
		got.Preview.Resolution != "1920 × 1080 · 16:9" || got.Preview.History != "accepted" || got.Preview.Loading {
		t.Fatalf("got preview %+v", got.Preview)
	}
}

func TestPreviewOnlyPublishesCurrentAcceptance(t *testing.T) {
	t.Run("new history entry with same image and content", func(t *testing.T) {
		var advanced atomic.Bool
		var previews atomic.Int32
		started, oldCanceled := make(chan struct{}), make(chan struct{})
		path, _ := testSocket(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/status":
				history := "first"
				if advanced.Load() {
					history = "second"
				}
				_ = json.NewEncoder(w).Encode(previewStatus(history, "revision"))
			case "/v1/actions/next/for-instance":
				advanced.Store(true)
				_ = json.NewEncoder(w).Encode(previewStatus("second", "revision"))
			case "/v1/images/7/preview":
				if previews.Add(1) == 1 {
					close(started)
					<-r.Context().Done()
					close(oldCanceled)
					return
				}
				_ = json.NewEncoder(w).Encode(playback.ImagePreview{Version: control.APIVersion,
					ImageID: 7, Available: true, ContentRevision: "revision", MIMEType: "image/png",
					Width: 2, Height: 1, Data: []byte("current")})
			default:
				t.Errorf("unexpected request %s", r.URL)
			}
		})
		actions := make(chan Action, 1)
		visibility, states := startPreviewSession(t, path, actions)
		opened := visibility.Set(true)
		await(t, started, "old acceptance preview")
		actions <- Next
		await(t, oldCanceled, "preview cancellation on new acceptance")
		got := waitState(t, states, func(s State) bool { return s.View == opened && len(s.Preview.Data) != 0 })
		if string(got.Preview.Data) != "current" || previews.Load() != 2 {
			t.Fatalf("got %q after %d thumbnail reads", got.Preview.Data, previews.Load())
		}
	})

	t.Run("mismatched content revision", func(t *testing.T) {
		path, _ := testSocket(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/status" {
				_ = json.NewEncoder(w).Encode(previewStatus("first", "accepted-content"))
				return
			}
			_ = json.NewEncoder(w).Encode(playback.ImagePreview{Version: control.APIVersion,
				ImageID: 7, Available: true, ContentRevision: "other-content", MIMEType: "image/png",
				Width: 2, Height: 1, Data: []byte("other thumbnail")})
		})
		visibility, states := startPreviewSession(t, path, nil)
		opened := visibility.Set(true)
		got := waitState(t, states, func(s State) bool { return s.View == opened && s.Preview.Placeholder != "Loading preview…" })
		if len(got.Preview.Data) != 0 || got.Preview.Placeholder != "Preview unavailable" || !got.Next || !got.Pause {
			t.Fatalf("got state %+v", got)
		}
	})
}

func TestPreviewRetriesBusyAndTimeoutWhileOpen(t *testing.T) {
	var previews atomic.Int32
	path, _ := testSocket(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/status":
			_ = json.NewEncoder(w).Encode(previewStatus("accepted", "revision"))
		case "/v1/images/7/preview":
			switch previews.Add(1) {
			case 2:
				w.WriteHeader(http.StatusGatewayTimeout)
				_, _ = w.Write([]byte(`{"version":1,"error":{"code":"timeout","message":"timed out"}}`))
				return
			case 1:
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"version":1,"error":{"code":"busy","message":"cache is busy"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(playback.ImagePreview{Version: control.APIVersion,
				ImageID: 7, Available: true, ContentRevision: "revision", MIMEType: "image/png",
				Width: 2, Height: 1, Data: []byte("cached thumbnail")})
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	visibility, states := startPreviewSession(t, path, nil)
	opened := visibility.Set(true)
	got := waitState(t, states, func(s State) bool { return s.View == opened && len(s.Preview.Data) != 0 })
	if string(got.Preview.Data) != "cached thumbnail" || previews.Load() != 3 {
		t.Fatalf("got %q after %d thumbnail reads", got.Preview.Data, previews.Load())
	}
}

func TestPreviewRejectsReplacementServiceAfterRead(t *testing.T) {
	var replaced atomic.Bool
	path, _ := testSocket(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/status":
			status := previewStatus("first", "revision")
			if replaced.Load() {
				status.InstanceID = "replacement"
			}
			_ = json.NewEncoder(w).Encode(status)
		case "/v1/images/7/preview":
			replaced.Store(true)
			_ = json.NewEncoder(w).Encode(playback.ImagePreview{Version: control.APIVersion,
				ImageID: 7, Available: true, ContentRevision: "revision", MIMEType: "image/png",
				Width: 2, Height: 1, Data: []byte("replacement thumbnail")})
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	visibility, states := startPreviewSession(t, path, nil)
	visibility.Set(true)
	timeout := time.After(5 * time.Second)
	for open := true; open; {
		select {
		case state, ok := <-states:
			open = ok
			if len(state.Preview.Data) != 0 {
				t.Fatal("published thumbnail from a replacement service")
			}
		case <-timeout:
			t.Fatal("menu did not exit after the service was replaced")
		}
	}
	if !replaced.Load() {
		t.Fatal("menu exited before the preview read")
	}
}

func startPreviewSession(t *testing.T, path string, actions <-chan Action) (*Visibility, <-chan State) {
	t.Helper()
	return startMenuSession(t, path, actions, nil)
}

func startMenuSession(t *testing.T, path string, actions <-chan Action, images <-chan ImageRequest) (*Visibility, <-chan State) {
	t.Helper()
	session, err := Connect(t.Context(), path, "observed")
	if err != nil {
		t.Fatal(err)
	}
	visibility := NewVisibility()
	states, done := make(chan State, 16), make(chan struct{})
	go func() {
		defer close(done)
		defer close(states)
		session.Run(t.Context(), actions, images, nil, visibility, func(state State) {
			select {
			case states <- state:
			case <-t.Context().Done():
			}
		})
	}()
	t.Cleanup(func() {
		await(t, done, "preview session exit")
		session.Close()
	})
	return visibility, states
}
