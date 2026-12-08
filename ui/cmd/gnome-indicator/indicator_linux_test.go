package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/pelletier/go-toml/v2"
	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
	"github.com/vadim82/panora/internal/sources/local"
)

func TestPanelPauseEligibility(t *testing.T) {
	for _, test := range []struct {
		name     string
		status   control.Status
		applying bool
		want     string
	}{
		{name: "invalid settings", status: control.Status{ConfigurationInvalid: true}, want: "pause"},
		{name: "paused with invalid settings", status: control.Status{Paused: true, ConfigurationInvalid: true}, want: "resume"},
		{name: "service busy", status: control.Status{Busy: true, ConfigurationInvalid: true}},
		{name: "panel busy", status: control.Status{ConfigurationInvalid: true}, applying: true},
		{name: "uncertain", status: control.Status{Paused: true, Uncertain: true, ConfigurationInvalid: true}},
		{name: "setup required", status: control.Status{SetupRequired: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.status.InstanceID = "reviewed"
			test.status.HistoryCursor = 1
			state := projectStatus(test.status, "reviewed", test.applying)
			if pause, resume := state.action(rowPause), state.action(rowResume); pause+resume != test.want {
				t.Fatalf("pause = %q, resume = %q, want %q", pause, resume, test.want)
			}
			if state.next || state.previous {
				t.Fatal("navigation allowed with blocked playback")
			}
		})
	}
}

func TestPanelSavesPauseWithInvalidSettings(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	directory := t.TempDir()
	config := playback.DefaultConfig()
	config.Providers = []playback.ProviderConfig{{ID: "local", Enabled: true,
		Folders: []playback.FolderConfig{{ID: "test", Path: t.TempDir()}}}}
	valid, err := toml.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(directory, "config.toml")
	writeConfig := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(configPath, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeConfig(valid)
	options := playback.ServiceOptions{Request: playback.Request{ConfigPath: configPath,
		StatePath: filepath.Join(directory, "state.db"), CachePath: filepath.Join(directory, "cache"),
		Source: local.Provider{}, Options: config.Desktop.Options()}}
	service, err := playback.OpenService(ctx, options, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	path := servePanelControl(t, control.Handler(service))
	bus := connectTestBus(t, privateBus(t))
	menu := newPlaybackMenu(ctx, bus, path, service.Status().InstanceID, nil)

	waitForConfig := func(invalid bool) control.Status {
		t.Helper()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			status, err := control.Request(ctx, path, "")
			if err != nil {
				t.Fatal(err)
			}
			if status.ConfigurationInvalid == invalid {
				return status
			}
			select {
			case <-ctx.Done():
				t.Fatalf("configuration did not reach invalid=%v", invalid)
			case <-ticker.C:
			}
		}
	}
	writeConfig([]byte("[[invalid\n"))
	service.StartDiscovery()
	if status := waitForConfig(true); status.Paused || status.SetupRequired {
		t.Fatalf("expected a running service with invalid settings: %+v", status)
	} else {
		menu.publish(":1.100", status)
	}
	if failure := menu.Event(":1.100", rowPause, "clicked", dbus.MakeVariant(int32(0)), 0); failure != nil {
		t.Fatal(failure)
	}
	if status := waitForConfig(true); !status.Paused || status.NextAt != nil {
		t.Fatalf("panel did not pause the service with invalid settings: %+v", status)
	}
	writeConfig(valid)
	if status := waitForConfig(false); !status.Paused || status.NextAt != nil {
		t.Fatalf("repairing settings lost the saved pause: %+v", status)
	}
	service.Close()
	saved, err := playback.LoadState(options.Request.StatePath)
	if err != nil || !saved.Paused {
		t.Fatalf("pause was not persisted: %+v, %v", saved, err)
	}
}

func TestPanelUsesReadOnlyStatusAndGuardsExplicitActions(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 18*time.Second)
	defer cancel()
	address := privateBus(t)
	bus := connectTestBus(t, address)
	var requests, posts atomic.Int32
	opens := make(chan string, 2)
	var paused atomic.Bool
	path := servePanelControl(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/status":
		case r.Method == http.MethodPost && r.URL.RawQuery == "" && r.URL.Path == "/v1/actions/pause":
			paused.Store(true)
		case r.Method == http.MethodPost && r.URL.RawQuery == "" && r.URL.Path == "/v1/actions/resume":
			paused.Store(false)
		case r.Method == http.MethodPost && r.URL.RawQuery == "instance=reviewed" && r.URL.Path == "/v1/actions/pause/for-instance":
			posts.Add(1)
			paused.Store(true)
		default:
			t.Errorf("unexpected private API request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(control.Status{Version: control.APIVersion, InstanceID: "reviewed", Paused: paused.Load()})
	}))

	menu := newPlaybackMenu(ctx, bus, path, "reviewed", func(_ context.Context, token string) error {
		opens <- token
		return nil
	})
	if err := exportIndicator(bus, menu); err != nil {
		t.Fatal(err)
	}
	if err := claimIndicatorName(ctx, bus); err != nil {
		t.Fatal(err)
	}
	unrelated := connectTestBus(t, address)
	if err := claimIndicatorName(ctx, unrelated); err == nil {
		t.Fatal("a second indicator claimed the session name")
	}
	done := make(chan error, 1)
	go func() { done <- observe(ctx, bus, menu) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("observer exited: %v", err)
		}
	}()

	object := unrelated.Object(indicatorName, menuPath)
	var revision uint32
	var layout menuLayout
	call := object.CallWithContext(ctx, menuInterface+".GetLayout", 0, rowRoot, int32(-1), []string{})
	if err := call.Store(&revision, &layout); err != nil {
		t.Fatal(err)
	}
	// Check the wire variants before Store unwraps their struct values.
	wireLayout := call.Body[1].([]any)
	children := wireLayout[2].([]dbus.Variant)
	if revision != 1 || len(children) != len(menuItems) || children[0].Signature().String() != "(ia{sv}av)" {
		t.Fatalf("unexpected menu layout revision %d: %+v", revision, layout)
	}
	if requests.Load() != 0 {
		t.Fatal("the menu read the private socket without a watcher")
	}

	register := func(watcher *dbus.Conn, registrations <-chan string) {
		t.Helper()
		if reply, err := watcher.RequestName(watcherName, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			t.Fatalf("claim test watcher: %v, %v", reply, err)
		}
		select {
		case got := <-registrations:
			if got != string(itemPath) {
				t.Fatalf("registered name %q", got)
			}
		case <-ctx.Done():
			t.Fatal("the indicator never registered with the watcher")
		}
	}
	attach := func() (*dbus.Conn, <-chan string) {
		t.Helper()
		watcher := connectTestBus(t, address)
		registrations := make(chan string, 1)
		if err := watcher.Export(fakeWatcher{registrations}, watcherPath, watcherName); err != nil {
			t.Fatal(err)
		}
		register(watcher, registrations)
		return watcher, registrations
	}
	watcher, registrations := attach()
	var item map[string]dbus.Variant
	if err := watcher.Object(indicatorName, itemPath).CallWithContext(ctx, "org.freedesktop.DBus.Properties.GetAll", 0, itemInterface).Store(&item); err != nil {
		t.Fatal(err)
	}
	if item["Menu"].Value() != menuPath || item["IconName"].Value() != "panora" {
		t.Fatalf("unexpected StatusNotifierItem properties: %+v", item)
	}

	sendEvent := func(sender *dbus.Conn, id int32, event string) {
		t.Helper()
		err := sender.Object(indicatorName, menuPath).CallWithContext(ctx, menuInterface+".Event", 0,
			id, event, dbus.MakeVariant(int32(0)), uint32(0)).Err
		if err != nil {
			t.Fatal(err)
		}
	}
	show := func(sender *dbus.Conn, id int32) bool {
		t.Helper()
		var changed bool
		if err := sender.Object(indicatorName, menuPath).CallWithContext(ctx,
			menuInterface+".AboutToShow", 0, id).Store(&changed); err != nil {
			t.Fatal(err)
		}
		return changed
	}
	checkRotation := func(sender *dbus.Conn, paused bool) {
		t.Helper()
		var rows []menuRow
		if err := sender.Object(indicatorName, menuPath).CallWithContext(ctx, menuInterface+".GetGroupProperties", 0,
			[]int32{rowState, rowPause, rowResume}, []string{"label", "visible", "enabled"}).Store(&rows); err != nil {
			t.Fatal(err)
		}
		label := "Rotation running"
		if paused {
			label = "Rotation paused"
		}
		if len(rows) != 3 || rows[0].Properties["label"].Value() != label ||
			rows[1].Properties["visible"].Value() != !paused || rows[2].Properties["visible"].Value() != paused ||
			rows[1].Properties["enabled"].Value() != !paused || rows[2].Properties["enabled"].Value() != paused {
			t.Fatalf("expected %q and the matching action: %+v", label, rows)
		}
	}
	externalAction := func(action string) {
		t.Helper()
		if _, err := control.Request(ctx, path, action); err != nil {
			t.Fatal(err)
		}
	}
	checkRotation(watcher, false)
	before := requests.Load()
	if show(unrelated, rowRoot) || show(watcher, rowNext) || requests.Load() != before {
		t.Fatal("an unrelated caller or non-submenu row refreshed playback")
	}
	for _, pause := range []bool{true, false, true, false} {
		if pause {
			externalAction("pause")
		} else {
			externalAction("resume")
		}
		sendEvent(watcher, rowRoot, "opened")
		if !show(watcher, rowRoot) {
			t.Fatalf("AboutToShow did not publish the new paused=%v state", pause)
		}
		checkRotation(watcher, pause)
		sendEvent(watcher, rowRoot, "closed")
	}
	before = requests.Load()
	timer := time.NewTimer(openPollInterval + 100*time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		t.Fatal("timed out checking idle requests")
	case <-timer.C:
	}
	if requests.Load() != before {
		t.Fatalf("closed panel read the private socket: %d requests", requests.Load()-before)
	}

	sendEvent(unrelated, rowNext, "clicked")
	sendEvent(watcher, rowNext, "hovered")
	sendEvent(watcher, rowPrevious, "clicked")
	sendEvent(watcher, rowResume, "clicked")
	for sender, token := range map[*dbus.Conn]string{watcher: "on-click", unrelated: "ignore"} {
		if err := sender.Object(indicatorName, itemPath).CallWithContext(ctx,
			itemInterface+".ProvideXdgActivationToken", 0, token).Err; err != nil {
			t.Fatal(err)
		}
	}
	sendEvent(watcher, rowOpen, "clicked")
	sendEvent(watcher, rowOpen, "clicked")
	if posts.Load() != 0 || len(opens) != 2 || <-opens != "on-click" || <-opens != "" {
		t.Fatalf("unexpected dispatch or activation token after read-only events: actions=%d", posts.Load())
	}
	externalAction("pause")
	// Verify the live check still blocks a click on a previously advertised row.
	sendEvent(watcher, rowPause, "clicked")
	if posts.Load() != 0 {
		t.Fatal("a stale Pause row dispatched an action")
	}
	externalAction("resume")
	sendEvent(watcher, rowPause, "clicked")
	sendEvent(watcher, rowPause, "clicked")
	if posts.Load() != 1 || !paused.Load() {
		t.Fatalf("expected one guarded pause call, got %d", posts.Load())
	}

	// The GNOME extension can relinquish its name and reclaim it on the same connection.
	if reply, err := watcher.ReleaseName(watcherName); err != nil || reply != dbus.ReleaseNameReplyReleased {
		t.Fatalf("release test watcher: %v, %v", reply, err)
	}
	register(watcher, registrations)
	checkRotation(watcher, true)
	watcher.Close()
	replacement, _ := attach()
	checkRotation(replacement, true)
}

func servePanelControl(t *testing.T, handler http.Handler) string {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "run")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "control.sock")
	listener, err := control.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{ReadHeaderTimeout: time.Second, Handler: handler}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = server.Close()
		<-done
		_ = listener.Close()
	})
	return path
}

type fakeWatcher struct{ registered chan<- string }

func (w fakeWatcher) RegisterStatusNotifierItem(name string) *dbus.Error {
	select {
	case w.registered <- name:
	default:
	}
	return nil
}

func privateBus(t *testing.T) string {
	t.Helper()
	binary, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon is required for an isolated session bus test")
	}
	cmd := exec.CommandContext(t.Context(), binary, "--session", "--nofork", "--print-address=1")
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	scanner := bufio.NewScanner(output)
	if !scanner.Scan() {
		t.Fatalf("read private D-Bus address: %v", scanner.Err())
	}
	return scanner.Text()
}

func connectTestBus(t *testing.T, address string) *dbus.Conn {
	t.Helper()
	bus, err := dbus.Connect(address, dbus.WithContext(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bus.Close() })
	return bus
}
