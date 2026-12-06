package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/vadim82/panora/internal/localfiles"
)

// GNOMEVideo holds the write end of the active renderer's lifetime pipe.
// Closing it (including on process exit) reveals GNOME's saved background.
type GNOMEVideo struct {
	mu    sync.Mutex
	lease *os.File
}

func (b GNOMEBackend) LocalVideo(ctx context.Context) VideoCapability {
	if b.video == nil {
		return VideoCapability{}
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			return VideoCapability{}
		}
	}
	probe, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	reply, err := gnomeVideoCall(probe, nil, "Ready")
	return VideoCapability{Available: err == nil && strings.TrimSpace(reply) == "(true,)"}
}

func gnomeVideoCall(ctx context.Context, files []*os.File, method string, arguments ...string) (string, error) {
	args := []string{"call", "--session", "--dest", "org.gnome.Shell", "--object-path", "/io/github/vadim82/Panora/Video", "--method", "io.github.vadim82.Panora.Video1." + method}
	return runBackendCommandWithFiles(ctx, 256, files, "gdbus", append(args, arguments...)...)
}

func (v *GNOMEVideo) play(ctx context.Context, path string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	clip, err := localfiles.OpenRegular(path)
	if err != nil {
		return fmt.Errorf("open validated GNOME video: %w", err)
	}
	defer clip.Close()
	lease, owner, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("open GNOME video lifetime pipe: %w", err)
	}
	defer lease.Close()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	// gdbus transfers typed handle arguments from its inherited descriptor table.
	reply, err := gnomeVideoCall(ctx, []*os.File{clip, lease}, "Play", "3", "4")
	if err != nil || strings.TrimSpace(reply) != "(true,)" {
		owner.Close()
		if err != nil {
			return fmt.Errorf("start GNOME video renderer: %w", err)
		}
		return fmt.Errorf("GNOME renderer did not accept a video frame")
	}
	if v.lease != nil {
		v.lease.Close()
	}
	v.lease = owner
	return nil
}

func (v *GNOMEVideo) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.lease != nil {
		v.lease.Close()
		v.lease = nil
	}
}
