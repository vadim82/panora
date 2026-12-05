package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGNOMEWallpaper(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("GNOME session probe requires Linux")
	}
	dir := t.TempDir()
	t.Setenv("PANORA_GNOME_SETTINGS", dir)
	t.Setenv("PANORA_GNOME_OWNER", "true")
	t.Setenv("PANORA_GNOME_LOCK", "")
	t.Setenv("PANORA_GNOME_SET_FAILURE", "")
	t.Setenv("PANORA_GNOME_UNCONFIRMED", "")
	fakeBackendCommands(t, map[string]string{
		"gdbus": `test "$*" = "call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus --method org.freedesktop.DBus.NameHasOwner org.gnome.Shell" || exit 2
printf '(%s,)\n' "$PANORA_GNOME_OWNER"`,
		"gsettings": `test "$2" = "org.gnome.desktop.background" || exit 2
case "$1" in
  writable)
    if [ "$3" = "$PANORA_GNOME_LOCK" ]; then echo false; else echo true; fi ;;
  set)
    test "$3" != "$PANORA_GNOME_SET_FAILURE" || exit 1
    printf '%s\n' "$4" > "$PANORA_GNOME_SETTINGS/$3" ;;
  get)
    if [ "$3" = "$PANORA_GNOME_UNCONFIRMED" ]; then echo "''"; else
        IFS= read -r value < "$PANORA_GNOME_SETTINGS/$3"
        printf '%s\n' "$value"
    fi ;;
  *) exit 2 ;;
esac`,
	})
	backend := GNOMEBackend{}
	if err := backend.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("probe wrote settings: %v, %v", entries, err)
	}
	capabilities, err := InspectCapabilities(t.Context(), "gnome")
	if err != nil || capabilities.Backend != "gnome" || capabilities.Geometry.State != "unsupported" ||
		capabilities.IndependentOutputs || len(capabilities.Presentations) != 3 ||
		!capabilities.Presentations[0].Available || capabilities.Presentations[1].Available || capabilities.Presentations[2].Available {
		t.Fatalf("unexpected GNOME capabilities: %+v, %v", capabilities, err)
	}
	t.Setenv("PANORA_GNOME_OWNER", "false")
	if err := backend.Probe(t.Context()); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("accepted a session without GNOME Shell: %v", err)
	}
	t.Setenv("PANORA_GNOME_OWNER", "true")
	t.Setenv("PANORA_GNOME_LOCK", "picture-uri-dark")
	if err := backend.Probe(t.Context()); err == nil || !strings.Contains(err.Error(), "picture-uri-dark is locked") {
		t.Fatalf("accepted a locked dark setting: %v", err)
	}
	t.Setenv("PANORA_GNOME_LOCK", "")

	path := "/wallpapers/one #'%?.png"
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{Fit: "crop"}); err == nil {
		t.Fatal("GNOME accepted Panora crop")
	}
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{Fit: "auto"}); err != nil {
		t.Fatal(err)
	}
	for _, key := range gnomeWallpaperKeys {
		content, err := os.ReadFile(filepath.Join(dir, key))
		const expected = "'file:///wallpapers/one%20%23%27%25%3F.png'\n"
		if err != nil || string(content) != expected {
			t.Errorf("GNOME setting %s: %q, %v", key, content, err)
		}
	}
	t.Setenv("PANORA_GNOME_SET_FAILURE", "picture-uri-dark")
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{}); err == nil || !strings.Contains(err.Error(), "set GNOME wallpaper setting picture-uri-dark") {
		t.Fatalf("acknowledged a partial write: %v", err)
	}
	t.Setenv("PANORA_GNOME_SET_FAILURE", "")
	t.Setenv("PANORA_GNOME_UNCONFIRMED", "picture-uri")
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{}); err == nil || !strings.Contains(err.Error(), "did not retain wallpaper setting picture-uri") {
		t.Fatalf("acknowledged an unconfirmed write: %v", err)
	}
}
