package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/desktop"
	"github.com/vadim82/panora/internal/playback"
	"github.com/vadim82/panora/internal/shellview"
)

func TestShellSnapshotRealServiceIsReadOnly(t *testing.T) {
	options, socket := serviceFixture(t)
	backend := &fakeWallpaperBackend{}
	launchService(t, options, socket, func(context.Context) (desktop.WallpaperBackend, error) { return backend, nil })
	awaitDiscovery(t, socket)
	instance := cliStatus(t, socket, "status").InstanceID
	_, err := exclusionCLI(t, "next", "--socket", socket, "--instance", "stale-instance")
	var apiErr *control.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "instance_changed" {
		t.Fatalf("stale service action: %v", err)
	}
	if _, err := exclusionCLI(t, "next", "--socket", socket, "--instance", instance); err != nil {
		t.Fatal(err)
	}
	config, err := control.ReadConfiguration(t.Context(), socket)
	if err != nil || len(config.Folders) != 1 {
		t.Fatalf("could not read fixture folder: %+v, %v", config.Folders, err)
	}
	name := "Favorites"
	if _, err := control.UpdateFolder(t.Context(), socket, playback.UpdateFolderRequest{
		Revision: config.Revision, ID: config.Folders[0].ID, Name: &name,
	}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, err := control.Request(t.Context(), socket, "")
		if err == nil && status.CurrentImage != nil && status.CurrentImage.SourceName == name {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status did not reflect the saved source name: %+v, %v", status.CurrentImage, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, preview := range []bool{false, true} {
		args := []string{"shell", "snapshot", "--socket", socket}
		if preview {
			args = append(args, "--preview")
		}
		raw, err := exclusionCLI(t, args...)
		if err != nil {
			t.Fatal(err)
		}
		var snapshot shellview.Snapshot
		if err := json.Unmarshal([]byte(raw), &snapshot); err != nil || !snapshot.Connected || snapshot.Image == nil {
			t.Fatalf("snapshot=%s, error=%v", raw, err)
		}
		if preview && (!strings.HasPrefix(snapshot.Image.DataURI, "data:image/png;base64,") || snapshot.Image.PreviewState != "available" || snapshot.Image.Origin != "Local folders" || snapshot.Image.SourceName != name || snapshot.Image.Width != 2) {
			t.Fatalf("preview=%+v", snapshot.Image)
		}
		if !preview && (snapshot.Image.DataURI != "" || snapshot.Image.PreviewState != "not_requested" || snapshot.Image.Title != "Accepted image" || snapshot.Image.SourceName != "" || snapshot.Image.Width != 0) {
			t.Fatalf("ordinary polling included image details: %+v", snapshot.Image)
		}
		if strings.Contains(raw, options.Request.ConfigPath) || strings.Contains(raw, "original_path") {
			t.Fatalf("snapshot exposed paths: %s", raw)
		}
	}
	if backend.calls != 1 {
		t.Fatalf("expected one wallpaper change from the matching action: %d calls", backend.calls)
	}
}
