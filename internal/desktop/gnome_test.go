package desktop

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fakeGNOMESession(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("GNOME session probe requires Linux")
	}
	dir := t.TempDir()
	t.Setenv("PANORA_GNOME_SETTINGS", dir)
	t.Setenv("PANORA_GNOME_DISPLAY", gnomeDisplayState)
	t.Setenv("PANORA_GNOME_OWNER", "true")
	t.Setenv("PANORA_GNOME_LOCK", "")
	t.Setenv("PANORA_GNOME_SET_FAILURE", "")
	t.Setenv("PANORA_GNOME_UNCONFIRMED", "")
	fakeBackendCommands(t, map[string]string{
		gnomeSizeHelperName: `test -r /dev/fd/3 && test -n "$PANORA_GNOME_SIZE" && echo "$PANORA_GNOME_SIZE"`,
		"gdbus": `test "$*" = "call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus --method org.freedesktop.DBus.NameHasOwner org.gnome.Shell" || exit 2
printf '(%s,)\n' "$PANORA_GNOME_OWNER"`,
		"busctl": `test "$*" = "--user --auto-start=no --json=short call org.gnome.Mutter.DisplayConfig /org/gnome/Mutter/DisplayConfig org.gnome.Mutter.DisplayConfig GetCurrentState" || exit 2
if [ -n "$PANORA_GNOME_CHANGE" ]; then
    if [ -f "$PANORA_GNOME_CHANGE" ]; then echo "$PANORA_GNOME_CHANGED_STATE"; exit; fi
    : > "$PANORA_GNOME_CHANGE"
fi
echo "$PANORA_GNOME_DISPLAY"`,
		"gsettings": `test "$2" = "org.gnome.desktop.background" || exit 2
case "$1" in
  writable)
    if [ "$3" = "$PANORA_GNOME_LOCK" ]; then echo false; else echo true; fi ;;
  set)
    test "$3" != "$PANORA_GNOME_SET_FAILURE" || exit 1
    printf '%s\n' "$4" > "$PANORA_GNOME_SETTINGS/$3" ;;
  get)
    if [ "$3" = "$PANORA_GNOME_UNCONFIRMED" ]; then echo "''"; else
        value="''"
        if [ -f "$PANORA_GNOME_SETTINGS/$3" ]; then IFS= read -r value < "$PANORA_GNOME_SETTINGS/$3"; fi
        printf '%s\n' "$value"
    fi ;;
  *) exit 2 ;;
esac`,
	})
	return dir
}

func TestGNOMEWallpaper(t *testing.T) {
	dir := fakeGNOMESession(t)
	backend := GNOMEBackend{}
	if err := backend.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("probe wrote settings: %v, %v", entries, err)
	}
	capabilities, err := InspectCapabilities(t.Context(), "gnome")
	if err != nil || capabilities.Backend != "gnome" || capabilities.Geometry.State != "known" ||
		len(capabilities.Geometry.Displays) != 1 || capabilities.Geometry.Displays[0] != (DisplayGeometry{Name: "DP-1", Width: 2560, Height: 1440, Scale: 1.25}) ||
		capabilities.IndependentOutputs || len(capabilities.Presentations) != 3 ||
		!capabilities.Presentations[0].Available || !capabilities.Presentations[1].Available || !capabilities.Presentations[1].Upscale || !capabilities.Presentations[2].Available {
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
	if err := os.WriteFile(filepath.Join(dir, "picture-options"), []byte("'spanned'"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{Fit: "auto"}); err != nil {
		t.Fatal(err)
	}
	checkGNOMEValue(t, dir, "picture-options", "'spanned'")
	for _, key := range gnomeWallpaperKeys {
		content, err := os.ReadFile(filepath.Join(dir, key))
		const expected = "'file:///wallpapers/one%20%23%27%25%3F.png'\n"
		if err != nil || string(content) != expected {
			t.Errorf("GNOME setting %s: %q, %v", key, content, err)
		}
	}
	t.Setenv("PANORA_GNOME_SET_FAILURE", "picture-uri-dark")
	other := "/wallpapers/another.png"
	if err := backend.SetWallpaper(t.Context(), other, DisplayOptions{}); err == nil || !strings.Contains(err.Error(), "set GNOME wallpaper setting picture-uri-dark") {
		t.Fatalf("acknowledged a partial write: %v", err)
	}
	paths, err := GNOMEBackgroundPaths(t.Context())
	if err != nil || len(paths) != 2 || paths[0] != other || paths[1] != path {
		t.Fatalf("partial write left unexpected light/dark paths: %q, %v", paths, err)
	}
	t.Setenv("PANORA_GNOME_SET_FAILURE", "")
	t.Setenv("PANORA_GNOME_UNCONFIRMED", "picture-uri")
	if err := backend.SetWallpaper(t.Context(), path, DisplayOptions{}); err == nil || !strings.Contains(err.Error(), "did not retain wallpaper setting picture-uri") {
		t.Fatalf("acknowledged an unconfirmed write: %v", err)
	}
}

const gnomeDisplayState = `{"type":"ua((ssss)a(siiddada{sv})a{sv})a(iiduba(ssss)a{sv})a{sv}","data":[3,
[[["DP-1","vendor","monitor","1"],[["preferred",1920,1080,60,1,[1],{"is-preferred":{"type":"b","data":true}}],["active",2560,1440,60,1,[1,1.25],{"is-current":{"type":"b","data":true}}]],{}],
 [["DP-2","vendor","monitor","2"],[["active",1920,1080,60,1,[1],{"is-current":{"type":"b","data":true}}]],{}]],
[[0,0,1.25,0,true,[["DP-1","vendor","monitor","1"]],{}]],{}]}`

func TestGNOMEMirroredDisplaysAreAmbiguous(t *testing.T) {
	reply := strings.Replace(gnomeDisplayState, `true,[["DP-1","vendor","monitor","1"]]`, `true,[["DP-1","vendor","monitor","1"],["DP-2","vendor","monitor","2"]]`, 1)
	geometry, err := parseGNOMEGeometry([]byte(reply))
	if err != nil || geometry.State != "ambiguous" || len(geometry.Displays) != 2 {
		t.Fatalf("mirrored geometry: %+v, %v", geometry, err)
	}
}

func checkGNOMEValue(t *testing.T, dir, key, want string) {
	t.Helper()
	value, err := os.ReadFile(filepath.Join(dir, key))
	if err != nil || strings.TrimSpace(string(value)) != want {
		t.Fatalf("%s = %q, want %q: %v", key, value, want, err)
	}
}

func TestGNOMEStillPlacement(t *testing.T) {
	dir := fakeGNOMESession(t)
	// Use a tiny physical 16 × 10 mode at 1.25 scale.
	t.Setenv("PANORA_GNOME_DISPLAY", strings.Replace(gnomeDisplayState, "2560,1440", "16,10", 1))
	path := filepath.Join(t.TempDir(), "still.png")
	for _, tc := range []struct {
		name          string
		width, height int
		options       DisplayOptions
		style         string
		orientedSize  string
	}{
		{"small", 5, 3, DisplayOptions{Fit: "contain"}, "'centered'", ""},
		{"large", 8, 19, DisplayOptions{Fit: "contain"}, "'scaled'", ""},
		{"enlarge small", 5, 3, DisplayOptions{Fit: "contain", Upscale: true}, "'scaled'", ""},
		{"landscape", 13, 5, DisplayOptions{Fit: "contain"}, "'centered'", "13 5"},
		{"turned upright", 13, 5, DisplayOptions{Fit: "contain"}, "'scaled'", "5 13"},
		{"crop", 5, 3, DisplayOptions{Fit: "crop"}, "'zoom'", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTestImage(t, path, tc.width, tc.height)
			t.Setenv("PANORA_GNOME_SIZE", tc.orientedSize)
			if err := (GNOMEBackend{}).SetWallpaper(t.Context(), path, tc.options); err != nil {
				t.Fatal(err)
			}
			checkGNOMEValue(t, dir, "picture-options", tc.style)
			if tc.options.Fit == "contain" {
				checkGNOMEValue(t, dir, "color-shading-type", "'solid'")
				checkGNOMEValue(t, dir, "primary-color", "'#000000'")
			}
			paths, err := GNOMEBackgroundPaths(t.Context())
			if err != nil || len(paths) != 2 || paths[0] != path || paths[1] != path {
				t.Fatalf("unexpected appearance slots %q: %v", paths, err)
			}
		})
	}
}

func TestGNOMEPlacementRestrictions(t *testing.T) {
	for _, tc := range []struct {
		name, state, locked string
		crop                bool
	}{
		{"unavailable geometry", "{}", "", true},
		{"multiple monitors", strings.Replace(gnomeDisplayState, `true,[["DP-1","vendor","monitor","1"]]`, `true,[["DP-1","vendor","monitor","1"],["DP-2","vendor","monitor","2"]]`, 1), "", true},
		{"rotated", strings.Replace(gnomeDisplayState, "1.25,0,true", "1.25,1,true", 1), "", true},
		{"locked style", gnomeDisplayState, "picture-options", false},
		{"locked color", gnomeDisplayState, "primary-color", true},
		{"locked shading", gnomeDisplayState, "color-shading-type", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := fakeGNOMESession(t)
			t.Setenv("PANORA_GNOME_DISPLAY", tc.state)
			t.Setenv("PANORA_GNOME_LOCK", tc.locked)
			caps, err := InspectCapabilities(t.Context(), "gnome")
			if err != nil || caps.State != "partial" || !caps.Presentations[0].Available || caps.Presentations[1].Available || caps.Presentations[1].Upscale || caps.Presentations[1].Reason == "" || caps.Presentations[2].Available != tc.crop {
				t.Fatalf("unexpected capabilities %+v: %v", caps, err)
			}
			backend := GNOMEBackend{}
			if err := backend.SetWallpaper(t.Context(), "/still.png", DisplayOptions{Fit: "contain", Upscale: true}); err == nil {
				t.Fatal("Fit accepted unsupported settings or layout")
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("rejected Fit wrote settings: %v, %v", entries, err)
			}
			if err := backend.SetWallpaper(t.Context(), "/still.png", DisplayOptions{Fit: "crop"}); (err == nil) != tc.crop {
				t.Fatalf("Crop writable=%t: %v", tc.crop, err)
			}
		})
	}
}

func TestGNOMEFitTopologyChangeBeforeDispatch(t *testing.T) {
	dir := fakeGNOMESession(t)
	t.Setenv("PANORA_GNOME_CHANGE", filepath.Join(t.TempDir(), "queried"))
	t.Setenv("PANORA_GNOME_CHANGED_STATE", strings.Replace(gnomeDisplayState, "1.25,0,true", "1.5,0,true", 1))
	err := (GNOMEBackend{}).SetWallpaperWithPreparation(t.Context(), t.Context(), "/still.png", DisplayOptions{Fit: "contain", Upscale: true}, func() error {
		t.Fatal("recorded intent for obsolete geometry")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "monitor changed") {
		t.Fatalf("topology change: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("changed topology reached GSettings: %v, %v", entries, err)
	}
}

func TestGNOMEFitWithoutHelper(t *testing.T) {
	fakeGNOMESession(t)
	if err := os.Remove(filepath.Join(os.Getenv("PATH"), gnomeSizeHelperName)); err != nil {
		t.Fatal(err)
	}
	caps, err := InspectCapabilities(t.Context(), "gnome")
	if err != nil || caps.Presentations[1].Available || !strings.Contains(caps.Presentations[1].Reason, gnomeSizeHelperName) || !caps.Presentations[0].Available || !caps.Presentations[2].Available {
		t.Fatalf("missing helper capabilities: %+v, %v", caps, err)
	}
	err = (GNOMEBackend{}).SetWallpaperWithPreparation(t.Context(), t.Context(), "/still.png", DisplayOptions{Fit: "contain"}, func() error {
		t.Fatal("dispatched without Fit helper")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), gnomeSizeHelperName) {
		t.Fatalf("expected helper installation details, got %v", err)
	}
}

func TestGNOMEFitRejectsUnconfirmedDimensions(t *testing.T) {
	fakeGNOMESession(t)
	path := filepath.Join(t.TempDir(), "still.png")
	writeTestImage(t, path, 13, 5)
	t.Setenv("PANORA_GNOME_DISPLAY", strings.Replace(gnomeDisplayState, "2560,1440", "16,10", 1))
	t.Setenv("PANORA_GNOME_SIZE", "31 7")
	err := (GNOMEBackend{}).SetWallpaperWithPreparation(t.Context(), t.Context(), path, DisplayOptions{Fit: "contain"}, func() error {
		t.Fatal("dispatched with mismatched dimensions")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "did not confirm") {
		t.Fatalf("unexpected error %v", err)
	}
}

// Run with the built helper on PATH to exercise the actual native decoder.
func TestGNOMEGlycinOrientation(t *testing.T) {
	helper, err := gnomeSizeHelper()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	display := DisplayGeometry{Width: 2560, Height: 1440}
	plain := filepath.Join(dir, "plain.png")
	writeTestImage(t, plain, 1920, 1080)
	if style, err := gnomeDownscaleOnly(t.Context(), helper, plain, display); err != nil || style != "'centered'" {
		t.Fatalf("unoriented PNG: style %q, error %v", style, err)
	}

	var raster bytes.Buffer
	if err := jpeg.Encode(&raster, image.NewGray(image.Rect(0, 0, 1600, 1000)), nil); err != nil {
		t.Fatal(err)
	}
	// JPEG APP1 contains a TIFF IFD0 with a single SHORT Orientation = 6.
	exif := []byte{
		0xff, 0xe1, 0, 34, 'E', 'x', 'i', 'f', 0, 0,
		'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0,
		0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0,
	}
	data := bytes.Join([][]byte{raster.Bytes()[:2], exif, raster.Bytes()[2:]}, nil)
	turned := filepath.Join(dir, "turned.jpg")
	if err := os.WriteFile(turned, data, 0600); err != nil {
		t.Fatal(err)
	}
	if style, err := gnomeDownscaleOnly(t.Context(), helper, turned, display); err != nil || style != "'scaled'" {
		t.Fatalf("upright 1000 × 1600 JPEG: style %q, error %v", style, err)
	}
}
