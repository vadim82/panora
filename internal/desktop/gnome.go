package desktop

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vadim82/panora/internal/localfiles"
)

const gnomeBackgroundSchema = "org.gnome.desktop.background"

var gnomeWallpaperKeys = [...]string{"picture-uri", "picture-uri-dark"}

type GNOMEBackend struct{ video *GNOMEVideo }

// Probe checks for the running GNOME Shell and writable wallpaper settings.
func (GNOMEBackend) Probe(ctx context.Context) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("GNOME wallpaper integration requires Linux")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	owner, err := runBackendCommand(ctx, "gdbus", "call", "--session", "--dest", "org.freedesktop.DBus", "--object-path", "/org/freedesktop/DBus", "--method", "org.freedesktop.DBus.NameHasOwner", "org.gnome.Shell")
	if err != nil {
		return fmt.Errorf("check GNOME Shell on the session bus: %w", err)
	}
	if strings.TrimSpace(owner) != "(true,)" {
		return fmt.Errorf("GNOME Shell is not running on the session bus")
	}
	return writableGNOMESettings(ctx, gnomeWallpaperKeys[:]...)
}

func writableGNOMESettings(ctx context.Context, keys ...string) error {
	for _, key := range keys {
		writable, err := runBackendCommand(ctx, "gsettings", "writable", gnomeBackgroundSchema, key)
		if err != nil {
			return fmt.Errorf("check GNOME wallpaper setting %s: %w", key, err)
		}
		if strings.TrimSpace(writable) != "true" {
			return fmt.Errorf("GNOME wallpaper setting %s is locked", key)
		}
	}
	return nil
}

// GNOMEBackgroundPaths reads the light and dark stills retained underneath
// the video layer. The two slots can differ after an interrupted apply.
func GNOMEBackgroundPaths(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var paths []string
	for _, key := range gnomeWallpaperKeys {
		value, err := runBackendCommand(ctx, "gsettings", "get", gnomeBackgroundSchema, key)
		if err != nil {
			return nil, fmt.Errorf("read GNOME background %s: %w", key, err)
		}
		// Panora writes percent-escaped file URIs. Other wallpaper sources
		// (including empty strings) do not identify managed cache files.
		value = strings.TrimSpace(value)
		if len(value) < 2 || (value[0] != '\'' && value[0] != '"') || value[len(value)-1] != value[0] {
			return nil, fmt.Errorf("unexpected GNOME background value for %s", key)
		}
		uri, err := url.Parse(value[1 : len(value)-1])
		if err == nil && uri.Scheme == "file" && (uri.Host == "" || uri.Host == "localhost") && filepath.IsAbs(uri.Path) {
			paths = append(paths, uri.Path)
		}
	}
	return paths, nil
}

func (backend GNOMEBackend) SetWallpaper(ctx context.Context, path string, options DisplayOptions) error {
	return backend.SetWallpaperWithPreparation(ctx, ctx, path, options, func() error { return nil })
}

// SetWallpaperWithPreparation finishes read-only checks and Fit preparation
// before playback records an intent. GNOME receives the original image.
func (backend GNOMEBackend) SetWallpaperWithPreparation(ctx, preparation context.Context, path string, options DisplayOptions, beforeDispatch func() error) error {
	if err := options.Validate(); err != nil {
		return err
	}
	if (options.Fit == "" || options.Fit == "auto") && options.Upscale {
		return fmt.Errorf("GNOME Automatic uses the desktop's placement; choose Fit to enlarge smaller images")
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("GNOME wallpaper path must be absolute")
	}
	if localfiles.IsMP4(path) {
		if backend.video == nil {
			return fmt.Errorf("GNOME video wallpaper requires the running Panora service")
		}
		capability := backend.LocalVideo(preparation)
		if !capability.Available {
			return fmt.Errorf("GNOME video renderer is unavailable")
		}
		return backend.video.play(ctx, path, capability.CoveragePause, beforeDispatch)
	}

	preparation, cancelPreparation := context.WithTimeout(preparation, 15*time.Second)
	defer cancelPreparation()
	var settings []gnomeSetting
	switch options.Fit {
	case "contain":
		if err := writableGNOMESettings(preparation, "picture-options", "color-shading-type", "primary-color"); err != nil {
			return err
		}
		target, err := gnomeFitTarget(preparation)
		if err != nil {
			return err
		}
		helper, err := gnomeSizeHelper()
		if err != nil {
			return err
		}
		style := "'scaled'"
		if !options.Upscale {
			style, err = gnomeDownscaleOnly(preparation, helper, path, target)
			if err != nil {
				return err
			}
		}
		current, err := gnomeFitTarget(preparation)
		if err != nil {
			return err
		}
		if current != target {
			return fmt.Errorf("GNOME monitor changed during Fit preparation; retry with the current desktop")
		}
		settings = append(settings, gnomeSetting{"color-shading-type", "'solid'"}, gnomeSetting{"primary-color", "'#000000'"}, gnomeSetting{"picture-options", style})
	case "crop":
		if err := writableGNOMESettings(preparation, "picture-options"); err != nil {
			return err
		}
		settings = append(settings, gnomeSetting{"picture-options", "'zoom'"})
	}

	uri := (&url.URL{Scheme: "file", Path: path}).String()
	// Supply a GVariant string literal so the escaped URI round-trips exactly.
	value := "'" + strings.ReplaceAll(uri, "'", "%27") + "'"
	for _, key := range gnomeWallpaperKeys {
		settings = append(settings, gnomeSetting{key, value})
	}
	if err := preparation.Err(); err != nil {
		return err
	}
	if err := beforeDispatch(); err != nil {
		return err
	}
	if err := setGNOMEBackground(ctx, settings); err != nil {
		return err
	}
	if backend.video != nil {
		backend.video.Close()
	}
	return nil
}

type gnomeSetting struct{ key, value string }

func setGNOMEBackground(ctx context.Context, settings []gnomeSetting) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, setting := range settings {
		if _, err := runBackendCommand(ctx, "gsettings", "set", gnomeBackgroundSchema, setting.key, setting.value); err != nil {
			return fmt.Errorf("set GNOME wallpaper setting %s: %w", setting.key, err)
		}
	}
	for _, setting := range settings {
		current, err := runBackendCommand(ctx, "gsettings", "get", gnomeBackgroundSchema, setting.key)
		if err != nil {
			return fmt.Errorf("confirm GNOME wallpaper setting %s: %w", setting.key, err)
		}
		if strings.TrimSpace(current) != setting.value {
			return fmt.Errorf("GNOME did not retain wallpaper setting %s", setting.key)
		}
	}
	return nil
}
