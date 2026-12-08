package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
	"github.com/vadim82/panora/internal/shellview"
)

type retiringWatcherItem struct {
	path      atomic.Value
	inspected chan struct{}
}

func (w *retiringWatcherItem) Get(iface, property string) (dbus.Variant, *dbus.Error) {
	if iface != watcherName || property != "RegisteredStatusNotifierItems" {
		return dbus.Variant{}, failed("Unknown property")
	}
	items := []string{":1.90/other/StatusNotifierItem"}
	if path, _ := w.path.Load().(string); path != "" {
		items = append(items, path)
		select {
		case w.inspected <- struct{}{}:
		default:
		}
	}
	return dbus.MakeVariant(items), nil
}

// Hold one GUI bus connection across enable/disable as GNOME Shell does.
func TestNativePanelHandoff(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	address := privateBus(t)
	manager := connectTestBus(t, address)
	shell := connectTestBus(t, address)
	claim := func(name string) {
		t.Helper()
		if err := claimName(ctx, shell, name); err != nil {
			t.Fatal(err)
		}
	}
	claim("org.gnome.Shell")
	registered := make(chan string, 4)
	if err := shell.Export(fakeWatcher{registered}, watcherPath, watcherName); err != nil {
		t.Fatal(err)
	}
	retiring := &retiringWatcherItem{inspected: make(chan struct{}, 1)}
	if err := shell.Export(retiring, watcherPath, "org.freedesktop.DBus.Properties"); err != nil {
		t.Fatal(err)
	}
	claim(watcherName)
	var posts atomic.Int32
	path := servePanelControl(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/status" {
			posts.Add(1)
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(control.Status{Version: 1, InstanceID: "observed", Paused: true})
	}))
	done := make(chan error, 1)
	go func() { done <- selectPresentation(ctx, manager, address, path, "observed") }()
	defer func() { cancel(); <-done }()
	fallback := func() string {
		t.Helper()
		select {
		case <-registered:
		case <-ctx.Done():
			t.Fatal("AppIndicator did not register")
		}
		if nameOwner(ctx, shell, panelInterface) != "" {
			t.Fatal("native and fallback presentations both attached")
		}
		return nameOwner(ctx, shell, indicatorName)
	}
	for _, prefix := range []string{"", ":1.72@"} {
		old := fallback()
		retiring.path.Store(prefix + string(itemPath))
		claim(panelExtensionName)
		for range 2 {
			select {
			case <-retiring.inspected:
			case <-ctx.Done():
				t.Fatal("native handoff did not wait for the retiring AppIndicator")
			}
		}
		if nameOwner(ctx, shell, panelInterface) != "" {
			t.Fatal("native popup appeared while watcher still showed its fallback")
		}
		retiring.path.Store("")
		// The watcher's other item remains registered for the whole test.
		readyBy := time.Now().Add(time.Second)
		var owner string
		for owner == "" {
			if time.Now().After(readyBy) {
				t.Fatal("unrelated AppIndicator delayed the native panel")
			}
			owner = nameOwner(ctx, shell, panelInterface)
			time.Sleep(time.Millisecond)
		}
		if nameOwner(ctx, shell, old) != "" {
			t.Fatal("old AppIndicator still connected after native handoff")
		}
		obj := shell.Object(owner, panelPath)
		read := func(conn *dbus.Conn, view uint32) (shellview.Snapshot, error) {
			t.Helper()
			var text string
			err := conn.Object(owner, panelPath).CallWithContext(ctx, panelInterface+".Snapshot", 0, view, false).Store(&text)
			var snapshot shellview.Snapshot
			if err == nil {
				err = json.Unmarshal([]byte(text), &snapshot)
			}
			return snapshot, err
		}
		if _, err := read(manager, 1); err == nil {
			t.Fatal("unrelated client could read the popup")
		}
		if snap, err := read(shell, 1); err != nil || !snap.Paused || snap.InstanceID != "observed" {
			t.Fatalf("popup snapshot: %+v, %v", snap, err)
		}
		if err := obj.CallWithContext(ctx, panelInterface+".EndView", 0, uint32(1)).Err; err != nil {
			t.Fatal(err)
		}
		if _, err := read(shell, 1); err == nil {
			t.Fatal("closed popup refreshed")
		}
		if _, err := read(shell, 2); err != nil {
			t.Fatalf("popup did not reopen: %v", err)
		}
		var outcome string
		err := obj.CallWithContext(ctx, panelInterface+".Action", 0, "exclude", "other-service", "h1", "2").Store(&outcome)
		if err != nil || outcome != "instance_changed" {
			t.Fatalf("old service click: %s, %v", outcome, err)
		}
		if _, err := shell.ReleaseName(panelExtensionName); err != nil {
			t.Fatal(err)
		}
	}
	fallback()
	if posts.Load() != 0 {
		t.Fatalf("presentation changes dispatched %d unexpected requests", posts.Load())
	}
}

func TestNativePanelForwardsDisplayedImageAndCancelsClosedPreview(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	preview := make(chan struct{})
	var mutations atomic.Int32
	path := servePanelControl(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/status":
			_ = json.NewEncoder(w).Encode(control.Status{Version: 1, InstanceID: "reviewed", HistoryLength: 1,
				Current: &playback.Entry{ID: "new", ImageID: 5}})
		case "/v1/images/5/preview":
			close(preview)
			<-r.Context().Done()
		case "/v1/configuration":
			_ = json.NewEncoder(w).Encode(playback.Configuration{Version: 1, Revision: "revision"})
		case "/v1/wallpapers/save":
			var edit playback.SaveWallpaperRequest
			if err := json.NewDecoder(r.Body).Decode(&edit); err != nil || edit.History != "old" || edit.Instance != "reviewed" ||
				edit.ImageID != 4 || edit.Revision != "revision" {
				t.Errorf("save changed its target: %+v, %v", edit, err)
			}
			mutations.Add(1)
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"version":1,"error":{"code":"current_changed","message":"wallpaper changed"}}`))
		case "/v1/exclusions/current":
			q := r.URL.Query()
			if q.Get("instance") != "reviewed" || q.Get("history") != "old" || q.Get("image") != "4" {
				t.Errorf("exclude changed its target: %s", q)
			}
			mutations.Add(1)
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"version":1,"error":{"code":"current_changed","message":"wallpaper changed"}}`))
		default:
			t.Errorf("unexpected private request: %s", r.URL)
		}
	}))
	p := nativePanel{menu: newPlaybackMenu(ctx, nil, path, "reviewed", nil), owner: ":1.4"}
	done := make(chan *dbus.Error, 1)
	go func() { _, err := p.Snapshot(":1.4", 1, true); done <- err }()
	select {
	case <-preview:
	case <-ctx.Done():
		t.Fatal("preview never started")
	}
	p.EndView(":1.4", 1)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("published closed preview")
		}
	case <-ctx.Done():
		t.Fatal("preview was not canceled")
	}
	for _, action := range []string{"save", "exclude"} {
		if outcome, err := p.Action(":1.4", action, "reviewed", "old", "4"); err != nil || outcome != "current_changed" {
			t.Fatalf("%s: %s, %v", action, outcome, err)
		}
	}
	if mutations.Load() != 2 {
		t.Fatalf("dispatched %d image mutations", mutations.Load())
	}
}
