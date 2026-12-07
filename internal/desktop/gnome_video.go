package desktop

import (
	"bufio"
	"context"
	"errors"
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

const gnomeVideoBusName = "io.github.vadim82.Panora.Video1"
const gnomeVideoBusPath = "/io/github/vadim82/Panora/Video"

// WatchGNOMEVideo reports renderer activation, including after a Shell reload
// during lock or wake. The optional bus name has no activation service.
func WatchGNOMEVideo(ctx context.Context, ready, changed func()) error {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(child, "gdbus", "monitor", "--session", "--dest", gnomeVideoBusName, "--object-path", gnomeVideoBusPath)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Stderr = &commandOutput{limit: 4096, cancel: cancel}
	cmd.WaitDelay = time.Second
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start GNOME renderer observer: %w", err)
	}
	startup := time.AfterFunc(5*time.Second, cancel)
	defer startup.Stop()
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 256), 512)
	declared := false
	for scanner.Scan() {
		line := scanner.Text()
		owner := strings.HasPrefix(line, "The name "+gnomeVideoBusName+" is owned by :")
		if !declared && (owner || line == "The name "+gnomeVideoBusName+" does not have an owner") {
			startup.Stop()
			declared = true
			ready()
		}
		if owner || line == gnomeVideoBusPath+": "+gnomeVideoBusName+".Available ()" {
			changed()
		}
	}
	cancel()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if scanner.Err() != nil {
		return fmt.Errorf("read GNOME renderer events: %w", scanner.Err())
	}
	if err != nil {
		return fmt.Errorf("GNOME renderer observer stopped: %w", err)
	}
	return errors.New("GNOME renderer observer stopped")
}

func gnomeVideoCall(ctx context.Context, files []*os.File, method string, arguments ...string) (string, error) {
	// Only the running Shell receives the clip descriptor. The optional name
	// signals renderer lifecycle and may be unowned between sessions.
	args := []string{"call", "--session", "--dest", "org.gnome.Shell", "--object-path", gnomeVideoBusPath, "--method", gnomeVideoBusName + "." + method}
	return runBackendCommandWithFiles(ctx, 256, files, "gdbus", append(args, arguments...)...)
}

// ErrGNOMEVideoRejected means the renderer confirmed that it kept the previous wallpaper.
var ErrGNOMEVideoRejected = errors.New("GNOME video renderer rejected the replacement before presenting its first frame")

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
		if strings.TrimSpace(reply) == "(false,)" {
			return ErrGNOMEVideoRejected
		}
		return errors.New("missing or invalid GNOME video renderer acknowledgement")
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
