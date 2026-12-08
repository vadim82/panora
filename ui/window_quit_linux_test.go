package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/ui/internal/activation"
)

func privateWindowBus(t *testing.T, ctx context.Context) *dbus.Conn {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon is needed for an isolated session bus")
	}
	process := exec.CommandContext(ctx, daemon, "--session", "--print-address=1", "--nofork")
	output, err := process.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { process.Process.Kill(); process.Wait() })
	busAddress := bufio.NewScanner(output)
	if !busAddress.Scan() {
		t.Fatalf("read private D-Bus session address: %v", busAddress.Err())
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", busAddress.Text())
	bus, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bus.Close() })
	return bus
}

func TestDesktopActivationTargetsOnlyTheInstalledWindow(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	bus := privateWindowBus(t, ctx)
	socket := filepath.Join(t.TempDir(), "control.sock")
	tokens := make(chan string, 2)
	present := func(token string) { tokens <- token }
	closeEditor := serveDesktopWindow(ctx, socket, false, func() {}, present)
	if closeEditor == nil {
		t.Fatal("register connect-only window")
	}
	defer closeEditor()
	legacyCalls := make(chan string, 2)
	registerLegacy := func(managed bool) {
		t.Helper()
		id := "wails_app_" + strings.ReplaceAll(activation.WindowIdentity(socket, managed), ".", "_")
		name := "org." + id + ".SingleInstance"
		path := dbus.ObjectPath("/org/" + id + "/SingleInstance")
		if err := bus.Export(legacyWindow(func(message string) { legacyCalls <- message }), path, name); err != nil {
			t.Fatal(err)
		}
		if reply, err := bus.RequestName(name, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			t.Fatalf("claim legacy Wails name: %v, %v", reply, err)
		}
	}
	registerLegacy(false)
	if err := activation.Open(ctx, bus, socket, "unclaimed"); !dbusErrorIs(err, "ServiceUnknown") {
		t.Fatalf("connect-only window claimed installed activation: %v", err)
	}
	registerLegacy(true)
	if err := activation.Open(ctx, bus, socket, "for-existing-legacy-window"); err != nil {
		t.Fatalf("activate the legacy managed window: %v", err)
	}
	select {
	case got := <-legacyCalls:
		var request struct {
			Args             []string
			WorkingDirectory string
		}
		if err := json.Unmarshal([]byte(got), &request); err != nil || len(request.Args) != 0 || !filepath.IsAbs(request.WorkingDirectory) {
			t.Fatalf("invalid legacy Wails relaunch %q: %v", got, err)
		}
	case <-ctx.Done():
		t.Fatal("legacy window did not receive a relaunch")
	}
	closeManaged := serveDesktopWindow(ctx, socket, true, func() {}, present)
	if closeManaged == nil {
		t.Fatal("register managed window")
	}
	defer closeManaged()
	for _, token := range []string{"panel-click-token", ""} {
		if err := activation.Open(ctx, bus, socket, token); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-tokens:
			if got != token {
				t.Fatalf("presented token %q, want %q", got, token)
			}
		case <-ctx.Done():
			t.Fatal("window did not receive activation")
		}
	}
	if len(legacyCalls) != 0 {
		t.Fatal("the managed application endpoint did not take precedence over Wails")
	}
}

type legacyWindow func(string)

func (window legacyWindow) SendMessage(message string) *dbus.Error {
	window(message)
	return nil
}

func TestDesktopQuitTargetsExistingWindowsOfAcknowledgedService(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	bus := privateWindowBus(t, ctx)

	path := filepath.Join(t.TempDir(), "control.sock")
	if err := os.Chmod(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	listener, err := control.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	var managed, editor, unrelated, reopened, accepted atomic.Int32
	registerWindow := func(path string, isManaged bool, count *atomic.Int32) func() {
		return serveDesktopWindow(ctx, path, isManaged, func() { count.Add(1) }, nil)
	}
	closeManaged := registerWindow(path, true, &managed)
	if closeManaged == nil {
		t.Fatal("register managed window")
	}
	t.Cleanup(closeManaged)
	closeEditor := registerWindow(path, false, &editor)
	if closeEditor == nil {
		t.Fatal("register connect-only window")
	}
	t.Cleanup(closeEditor)
	closeUnrelated := registerWindow(filepath.Join(t.TempDir(), "control.sock"), false, &unrelated)
	if closeUnrelated == nil {
		t.Fatal("register unrelated window")
	}
	t.Cleanup(closeUnrelated)
	var replaceWindow, replacementRegistered atomic.Bool
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/shutdown" || r.URL.Query().Get("instance") != "observed" {
			http.Error(w, `{"error":{"code":"instance_changed","message":"different instance"}}`, http.StatusConflict)
			return
		}
		accepted.Add(1)
		if replaceWindow.Load() {
			closeManaged()
			if closeReopened := registerWindow(path, true, &reopened); closeReopened != nil {
				t.Cleanup(closeReopened)
				replacementRegistered.Store(true)
			}
		}
		_ = json.NewEncoder(w).Encode(control.ShutdownResult{Version: 1, Stopping: true, InstanceID: "observed"})
	})}
	defer server.Close()
	go server.Serve(listener)

	if _, err := quitDesktopInstance(ctx, bus, path, "stale"); err == nil || managed.Load() != 0 || editor.Load() != 0 {
		t.Fatalf("stale request affected existing windows: err=%v managed=%d connect-only=%d", err, managed.Load(), editor.Load())
	}
	if _, err := quitDesktopInstance(ctx, bus, path, "observed"); err != nil {
		t.Fatal(err)
	}
	if managed.Load() != 1 || editor.Load() != 1 || unrelated.Load() != 0 {
		t.Fatalf("quit targeted wrong windows: managed=%d connect-only=%d unrelated=%d", managed.Load(), editor.Load(), unrelated.Load())
	}
	closeEditor()
	replaceWindow.Store(true)
	if _, err := quitDesktopInstance(ctx, bus, path, "observed"); err != nil {
		t.Fatal(err)
	}
	if !replacementRegistered.Load() || managed.Load() != 1 || editor.Load() != 1 || unrelated.Load() != 0 || reopened.Load() != 0 || accepted.Load() != 2 {
		t.Fatalf("quit targeted wrong windows after replacement: managed=%d connect-only=%d unrelated=%d reopened=%d accepted=%d", managed.Load(), editor.Load(), unrelated.Load(), reopened.Load(), accepted.Load())
	}
}
