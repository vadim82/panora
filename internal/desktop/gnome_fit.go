package desktop

import (
	"context"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vadim82/panora/internal/localfiles"
)

const gnomeFitLayout = "GNOME Fit requires one unrotated monitor with valid geometry"

func gnomeFitDisplay(geometry Geometry) (DisplayGeometry, bool) {
	if geometry.State == "known" && len(geometry.Displays) == 1 && geometry.Displays[0].Transform == 0 {
		return geometry.Displays[0], true
	}
	return DisplayGeometry{}, false
}

func gnomeFitTarget(ctx context.Context) (DisplayGeometry, error) {
	geometry, err := gnomeGeometry(ctx)
	if err != nil {
		return DisplayGeometry{}, fmt.Errorf("query GNOME Fit display: %w", err)
	}
	display, ok := gnomeFitDisplay(geometry)
	if !ok {
		return DisplayGeometry{}, fmt.Errorf("%s; choose Automatic or Crop for this layout", gnomeFitLayout)
	}
	return display, nil
}

const gnomeSizeHelperName = "panora-gnome-image-size"

func gnomeSizeHelper() (string, error) {
	// Prefer the installed helper from the same package as the running CLI.
	if executable, err := os.Executable(); err == nil {
		path := filepath.Join(filepath.Dir(executable), "..", "lib", "panora", gnomeSizeHelperName)
		if helper, err := exec.LookPath(path); err == nil {
			return helper, nil
		}
	}
	if helper, err := exec.LookPath(gnomeSizeHelperName); err == nil {
		return helper, nil
	}
	return "", fmt.Errorf("GNOME Fit requires the Ubuntu package's %s helper or a source build on PATH", gnomeSizeHelperName)
}

func gnomeDownscaleOnly(ctx context.Context, helper, path string, target DisplayGeometry) (string, error) {
	f, err := localfiles.OpenRegular(path)
	if err != nil {
		return "", fmt.Errorf("open GNOME Fit source: %w", err)
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(io.LimitReader(fitReader{ctx, f}, maxFitLookupSourceBytes))
	if err != nil {
		return "", fmt.Errorf("decode GNOME Fit header: %w", err)
	}
	if err := validateFitSize(cfg.Width, cfg.Height); err != nil {
		return "", fmt.Errorf("GNOME Fit source: %w", err)
	}
	fits := cfg.Width <= target.Width && cfg.Height <= target.Height
	fitsTurned := cfg.Height <= target.Width && cfg.Width <= target.Height
	if fits != fitsTurned {
		// Orientation affects the choice. Read the same transformed dimensions
		// as Mutter, using the already-open file and a sandboxed Glycin loader.
		info, err := f.Stat()
		if err != nil {
			return "", fmt.Errorf("inspect GNOME Fit source: %w", err)
		}
		if info.Size() > maxFitLookupSourceBytes {
			return "", fmt.Errorf("GNOME orientation inspection is limited to %d MiB", maxFitLookupSourceBytes>>20)
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return "", fmt.Errorf("rewind GNOME Fit source: %w", err)
		}
		query, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		reply, err := runBackendCommandWithFiles(query, 64, []*os.File{f}, helper)
		if err != nil {
			return "", fmt.Errorf("inspect oriented GNOME image size: %w", err)
		}
		switch strings.TrimSpace(reply) {
		case fmt.Sprintf("%d %d", cfg.Width, cfg.Height):
		case fmt.Sprintf("%d %d", cfg.Height, cfg.Width):
			fits = fitsTurned
		default:
			return "", fmt.Errorf("Glycin did not confirm the image dimensions")
		}
	}
	if fits {
		return "'centered'", nil
	}
	return "'scaled'", nil
}
