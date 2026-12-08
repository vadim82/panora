package desktop

import (
	"context"
	"fmt"
	"image"
	"io"
	"path/filepath"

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

func gnomeDownscaleOnly(ctx context.Context, path string, target DisplayGeometry) (string, string, func(), error) {
	f, err := localfiles.OpenRegular(path)
	if err != nil {
		return "", "", nil, fmt.Errorf("open GNOME Fit source: %w", err)
	}
	cfg, _, err := image.DecodeConfig(io.LimitReader(fitReader{ctx, f}, maxFitLookupSourceBytes))
	f.Close()
	if err != nil {
		return "", "", nil, fmt.Errorf("decode GNOME Fit header: %w", err)
	}
	if err := validateFitSize(cfg.Width, cfg.Height); err != nil {
		return "", "", nil, fmt.Errorf("GNOME Fit source: %w", err)
	}
	// GNOME may orient the image using embedded metadata. Either native mode
	// is safe when both possible orientations call for the same scaling.
	fits := cfg.Width <= target.Width && cfg.Height <= target.Height
	fitsTurned := cfg.Height <= target.Width && cfg.Width <= target.Height
	if fits && fitsTurned {
		return path, "'centered'", nil, nil
	}
	if !fits && !fitsTurned {
		return path, "'scaled'", nil, nil
	}
	// A header alone cannot choose a native style for both orientations.
	// Use the same bounded, downscale-only raster contract as Omarchy.
	dir, err := fitCacheDirectory()
	if err != nil {
		return "", "", nil, err
	}
	rendered, release, err := prepareLockedFit(ctx, filepath.Join(dir, "gnome"), path, target.Width, target.Height, false, GNOMEBackgroundPaths)
	return rendered, "'scaled'", release, err
}
