package desktop

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWindowCoverageUsesUnionAndLeastCoveredMonitor(t *testing.T) {
	var monitors []coverageMonitor
	if err := json.Unmarshal([]byte(`[
		{"x":0,"y":-100,"width":200,"height":200,"scale":2,"activeWorkspace":{"id":1},"specialWorkspace":{"id":-2}},
		{"x":100,"y":0,"width":100,"height":200,"scale":1,"transform":1,"activeWorkspace":{"id":2},"dpmsStatus":true}
	]`), &monitors); err != nil {
		t.Fatal(err)
	}
	var windows []coverageWindow
	if err := json.Unmarshal([]byte(`[
		{"at":[-10,-100],"size":[70,100],"mapped":true,"workspace":{"id":1}},
		{"at":[40,-100],"size":[50,100],"mapped":true,"workspace":{"id":-2}},
		{"at":[0,-100],"size":[100,100],"mapped":true,"hidden":true,"workspace":{"id":1}},
		{"at":[0,-100],"size":[100,100],"mapped":true,"workspace":{"id":3}},
		{"at":[100,0],"size":[150,100],"mapped":true,"workspace":{"id":2}}
	]`), &windows); err != nil {
		t.Fatal(err)
	}
	if coverage, known := windowCoverage(monitors, windows); !known || coverage != 75 {
		t.Fatalf("two outputs: coverage=%v known=%v", coverage, known)
	}
	*monitors[1].DPMSStatus = false
	if coverage, known := windowCoverage(monitors, windows); !known || coverage != 90 {
		t.Fatalf("overlapping windows: coverage=%v known=%v", coverage, known)
	}
}

func TestCoveragePauseLeavesNativePauseAndReleasesItsOwnPause(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Omarchy coverage pause is Linux-only")
	}
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	if err := os.Mkdir(filepath.Join(dir, "owe"), 0700); err != nil {
		t.Fatal(err)
	}
	socket, err := net.Listen("unix", filepath.Join(dir, "owe", "render.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	write := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fakeBackendCommands(t, map[string]string{
		"hyprctl": `case "$2" in
		monitors) printf '%s\n' '[{"width":100,"height":100,"scale":1,"activeWorkspace":{"id":1}}]' ;;
		clients) printf '%s\n' '[{"at":[0,0],"size":[90,100],"mapped":true,"workspace":{"id":1}}]' ;;
		esac`,
		"owe": `case "$1" in
		status) /bin/cat "$XDG_RUNTIME_DIR/native" ;;
		render-status) /bin/cat "$XDG_RUNTIME_DIR/render" ;;
		render) printf '%s\n' "$2" >> "$XDG_RUNTIME_DIR/commands"; printf '%s\n' '{"status":"ok"}' ;;
		esac`,
	})
	const path = "/wallpaper.mp4"
	nativePlaying := `{"status":"ok","source_path":"/wallpaper.mp4","paused":false}`
	renderPlaying := `{"status":"ok","path":"/wallpaper.mp4","kind":"video","ready":true,"paused":false}`
	renderPaused := `{"status":"ok","path":"/wallpaper.mp4","kind":"video","ready":true,"paused":true}`
	write("native", nativePlaying)
	write("render", renderPlaying)
	var pause CoveragePause
	pause.Update(t.Context(), path, 85)
	write("render", renderPaused)
	write("native", `{"status":"ok","source_path":"/wallpaper.mp4","paused":true}`)
	pause.Update(t.Context(), path, 0)
	write("native", nativePlaying)
	// A pre-existing renderer pause is never acquired by the controller.
	pause.Update(t.Context(), path, 85)
	pause.Update(t.Context(), path, 0)
	write("render", renderPlaying)
	pause.Update(t.Context(), path, 85)
	write("render", renderPaused)
	pause.Update(t.Context(), path, 0)
	got, err := os.ReadFile(filepath.Join(dir, "commands"))
	if err != nil || string(got) != "{\"cmd\":\"pause\"}\n{\"cmd\":\"pause\"}\n{\"cmd\":\"resume\"}\n" {
		t.Fatalf("renderer commands=%q err=%v", got, err)
	}
}
