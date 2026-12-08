package desktop

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/vadim82/panora/internal/localfiles"
)

// GNOMEVideo holds the service end of the accepted renderer's lifetime socket.
// Closing it (including on process exit) reveals GNOME's saved background.
type GNOMEVideo struct {
	mu         sync.Mutex
	lease      *os.File
	controlled bool // The accepted PlayWithCoverage lease accepts threshold bytes.
	threshold  int
	observed   chan struct{}
	failedPath atomic.Pointer[string]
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
	reply, err := gnomeVideoCall(probe, nil, "CoverageReady")
	if err == nil {
		ready := strings.TrimSpace(reply) == "(true,)"
		return VideoCapability{Available: ready, CoveragePause: ready}
	}
	// Only a missing method identifies the legacy protocol. A timeout or
	// other transport failure must not silently disable live coverage control.
	if !strings.Contains(err.Error(), "GDBus.Error:org.freedesktop.DBus.Error.UnknownMethod:") {
		return VideoCapability{}
	}
	reply, err = gnomeVideoCall(probe, nil, "Ready")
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

func (v *GNOMEVideo) play(ctx context.Context, path string, controlled bool, beforeDispatch func() error) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	clip, err := localfiles.OpenRegular(path)
	if err != nil {
		return fmt.Errorf("open validated GNOME video: %w", err)
	}
	defer clip.Close()
	lease, owner, err := gnomeVideoLease()
	if err != nil {
		return fmt.Errorf("open GNOME video lifetime socket: %w", err)
	}
	defer lease.Close()
	if err := beforeDispatch(); err != nil {
		owner.Close()
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	// gdbus transfers typed handle arguments from its inherited descriptor table.
	method, arguments := "Play", []string{"3", "4"}
	if controlled {
		method = "PlayWithCoverage"
		arguments = append(arguments, strconv.Itoa(v.threshold))
	}
	reply, err := gnomeVideoCall(ctx, []*os.File{clip, lease}, method, arguments...)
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
	v.closeLease()
	v.lease, v.controlled = owner, controlled
	observed := make(chan struct{})
	v.observed = observed
	go func() {
		defer close(observed)
		// The lease is private to this Play call. An early failure byte stays
		// queued until acceptance. EOF alone also occurs on intentional stops.
		var marker [1]byte
		if n, _ := owner.Read(marker[:]); n == 1 && marker[0] == 'F' {
			v.failedPath.Store(&path)
		}
	}()
	return nil
}

// SetCoverage applies the published preference to the current and next clip.
func (v *GNOMEVideo) SetCoverage(threshold int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.threshold == threshold {
		return
	}
	v.threshold = threshold
	if v.lease != nil && v.controlled {
		_ = v.lease.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
		_, _ = v.lease.Write([]byte{byte(threshold)})
	}
}

func (v *GNOMEVideo) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.closeLease()
}

func (v *GNOMEVideo) closeLease() {
	if v.lease != nil {
		v.lease.Close()
		<-v.observed
		v.lease = nil
		v.failedPath.Store(nil)
	}
}

// Failed reports an unexpected frame or decoder loss for the current lease.
func (v *GNOMEVideo) Failed(path string) bool {
	failed := v.failedPath.Load()
	return failed != nil && *failed == path
}

func gnomeVideoLease() (renderer, owner *os.File, err error) {
	// Keep both ends out of unrelated processes, including on systems where
	// socketpair does not accept SOCK_CLOEXEC.
	syscall.ForkLock.RLock()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	// A pollable service endpoint lets Close interrupt and join a pending read.
	if err := syscall.SetNonblock(fds[1], true); err != nil {
		syscall.Close(fds[0])
		syscall.Close(fds[1])
		return nil, nil, err
	}
	return os.NewFile(uintptr(fds[0]), "GNOME renderer lease"), os.NewFile(uintptr(fds[1]), "GNOME service lease"), nil
}
