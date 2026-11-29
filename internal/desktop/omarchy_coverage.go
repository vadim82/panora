package desktop

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
)

type coverageMonitor struct {
	X, Y, Width, Height int
	Scale               float64
	Transform           int
	Disabled            bool
	DPMSStatus          *bool
	ActiveWorkspace     struct{ ID int }
	SpecialWorkspace    struct{ ID int }
}

type coverageWindow struct {
	At, Size               [2]int
	Mapped, Hidden, Pinned bool
	Workspace              struct{ ID int }
}

// Coverage returns the least-covered active display. OWE uses one decoder for
// all outputs, so a mostly uncovered output must keep that decoder playing.
func windowCoverage(monitors []coverageMonitor, windows []coverageWindow) (float64, bool) {
	coverage, known := 100.0, false
	for _, m := range monitors {
		if m.Disabled || m.DPMSStatus != nil && !*m.DPMSStatus {
			continue
		}
		if m.Width <= 0 || m.Height <= 0 || m.Scale < 0.1 || m.Scale > 16 || m.Transform < 0 || m.Transform > 7 {
			return 0, false
		}
		if m.Transform%2 != 0 {
			m.Width, m.Height = m.Height, m.Width
		}
		w, h := int(math.Round(float64(m.Width)/m.Scale)), int(math.Round(float64(m.Height)/m.Scale))
		if w <= 0 || h <= 0 || w > 100000 || h > 100000 || !displayCoordinate(m.X) || !displayCoordinate(m.Y) {
			return 0, false
		}
		screen := image.Rect(m.X, m.Y, m.X+w, m.Y+h)
		var clipped []image.Rectangle
		for _, window := range windows {
			workspace := window.Workspace.ID
			if !window.Mapped || window.Hidden || window.Size[0] <= 0 || window.Size[1] <= 0 ||
				!displayCoordinate(window.At[0]) || !displayCoordinate(window.At[1]) ||
				!displayCoordinate(window.Size[0]) || !displayCoordinate(window.Size[1]) ||
				(!window.Pinned && workspace != m.ActiveWorkspace.ID && (m.SpecialWorkspace.ID == 0 || workspace != m.SpecialWorkspace.ID)) {
				continue
			}
			x, y := window.At[0], window.At[1]
			rect := image.Rectangle{Min: image.Pt(x, y), Max: image.Pt(x+window.Size[0], y+window.Size[1])}.Intersect(screen)
			if !rect.Empty() {
				clipped = append(clipped, rect)
			}
		}
		known = true
		coverage = min(coverage, 100*float64(unionArea(clipped))/float64(int64(w)*int64(h)))
	}
	return coverage, known
}

func displayCoordinate(value int) bool { return value >= -1000000 && value <= 1000000 }

func unionArea(rectangles []image.Rectangle) int64 {
	edges := make([]int, 0, len(rectangles)*2)
	for _, rect := range rectangles {
		edges = append(edges, rect.Min.X, rect.Max.X)
	}
	slices.Sort(edges)
	edges = slices.Compact(edges)
	slices.SortFunc(rectangles, func(a, b image.Rectangle) int { return cmp.Compare(a.Min.Y, b.Min.Y) })
	var area int64
	for i := 1; i < len(edges); i++ {
		x, next := edges[i-1], edges[i]
		bottom, seen := 0, false
		for _, rect := range rectangles {
			if rect.Min.X > x || rect.Max.X < next {
				continue
			}
			// The first interval can begin above y=0 on a stacked display.
			top := rect.Min.Y
			if seen {
				top = max(top, bottom)
			}
			if rect.Max.Y > top {
				area += int64(next-x) * int64(rect.Max.Y-top)
				bottom = rect.Max.Y
				seen = true
			}
		}
	}
	return area
}

func readCoverage(ctx context.Context) (float64, bool) {
	var monitors []coverageMonitor
	var windows []coverageWindow
	if readCoverageJSON(ctx, "monitors", &monitors) != nil || readCoverageJSON(ctx, "clients", &windows) != nil || len(windows) > 256 {
		return 0, false
	}
	return windowCoverage(monitors, windows)
}

func readCoverageJSON(ctx context.Context, query string, result any) error {
	output, err := runBackendCommand(ctx, "hyprctl", "-j", query)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(output), result)
}

type oweCoverageStatus struct {
	Status, Path, Kind   string
	Paused, Ready, Intro bool
	SourcePath           string `json:"source_path"`
	AlwaysAnimate        bool   `json:"always_animate"`
}

// CoveragePause tracks a renderer pause independently of OWE's manual and idle
// pause flags. It is owned by one service goroutine.
type CoveragePause struct {
	owned os.FileInfo
	path  string
}

func (p *CoveragePause) Update(ctx context.Context, path string, threshold int) {
	if path == "" || threshold == 0 || (p.owned != nil && p.path != path) {
		p.Release(ctx)
		return
	}
	info := coverageRenderer()
	if info == nil || !sameRenderer(p.owned, info) {
		p.owned = nil
	}
	if info == nil {
		return
	}
	coverage, known := readCoverage(ctx)
	if !known || coverage < float64(max(1, threshold-3)) {
		p.Release(ctx)
		return
	}
	if coverage < float64(threshold) && p.owned == nil {
		return
	}
	native, err := readOWECoverageStatus(ctx, "status")
	if err != nil {
		return
	}
	if native.AlwaysAnimate || native.SourcePath != path {
		p.Release(ctx)
		return
	}
	if native.Paused || native.Intro {
		return
	}
	render, err := readOWECoverageStatus(ctx, "render-status")
	if err != nil || render.Path != path || render.Kind != "video" || !render.Ready || render.Intro || render.Paused || !sameRenderer(info, coverageRenderer()) {
		return
	}
	p.owned, p.path = info, path
	_ = rendererCoverageCommand(ctx, "pause")
}

func (p *CoveragePause) Release(ctx context.Context) {
	if p.owned == nil {
		return
	}
	if !sameRenderer(p.owned, coverageRenderer()) {
		p.owned = nil
		return
	}
	render, err := readOWECoverageStatus(ctx, "render-status")
	if err != nil {
		return
	}
	if render.Path != p.path || render.Intro || !render.Paused {
		p.owned = nil
		return
	}
	native, err := readOWECoverageStatus(ctx, "status")
	if err != nil {
		return
	}
	if native.Paused || native.Intro || native.SourcePath != p.path || !sameRenderer(p.owned, coverageRenderer()) {
		p.owned = nil
		return
	}
	if rendererCoverageCommand(ctx, "resume") != nil {
		return
	}
	// A native policy can change between the two IPC servers' requests.
	// Restore its pause if it raced with our resume.
	native, err = readOWECoverageStatus(ctx, "status")
	if err == nil && native.Paused && !native.Intro && native.SourcePath == p.path && sameRenderer(p.owned, coverageRenderer()) {
		_ = rendererCoverageCommand(ctx, "pause")
	}
	p.owned = nil
}

func coverageRenderer() os.FileInfo {
	runtime := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(runtime) {
		return nil
	}
	info, err := os.Lstat(filepath.Join(runtime, "owe", "render.sock"))
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return nil
	}
	return info
}

func sameRenderer(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b)
}

func readOWECoverageStatus(ctx context.Context, query string) (oweCoverageStatus, error) {
	var reply oweCoverageStatus
	output, err := runBackendCommand(ctx, "owe", query)
	if err != nil {
		return reply, err
	}
	err = parseOWECoverageResponse(output, &reply)
	return reply, err
}

func rendererCoverageCommand(ctx context.Context, command string) error {
	var reply oweCoverageStatus
	output, err := runBackendCommand(ctx, "owe", "render", fmt.Sprintf(`{"cmd":%q}`, command))
	if err != nil {
		return err
	}
	return parseOWECoverageResponse(output, &reply)
}

func parseOWECoverageResponse(output string, reply *oweCoverageStatus) error {
	if err := json.Unmarshal([]byte(output), reply); err != nil || reply.Status != "ok" {
		return fmt.Errorf("OWE did not acknowledge the request")
	}
	return nil
}
