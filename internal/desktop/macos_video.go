package desktop

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"time"
)

// MacOSVideo owns the renderer for one service. Its pipe is also a lifetime
// lease: the helper removes its windows when the service closes or disappears.
type MacOSVideo struct {
	mu        sync.Mutex
	threshold int
	path      string
	active    *macOSVideoProcess
}

func NewMacOSVideo() *MacOSVideo { return &MacOSVideo{threshold: 85} }

func (v *MacOSVideo) Backend() MacOSBackend { return MacOSBackend{video: v} }

func (v *MacOSVideo) Available() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	_, err := macOSVideoExecutable()
	return err == nil
}

func macOSVideoExecutable() (string, error) {
	executable, err := findMacOSHelper()
	if err != nil {
		return "", err
	}
	return macOSSpaceHelper(executable)
}

// InspectMacOSVideo runs AVFoundation against a service-owned private file.
func InspectMacOSVideo(ctx context.Context, path string, edge int) (image.Point, []byte, error) {
	executable, err := findMacOSHelper()
	if err != nil {
		return image.Point{}, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	output, err := runBackendCommandWithLimit(ctx, (2<<20)+8, executable, "video-info", path, strconv.Itoa(edge))
	if err != nil {
		return image.Point{}, nil, fmt.Errorf("inspect local MP4: %w", err)
	}
	if len(output) <= 8 {
		return image.Point{}, nil, fmt.Errorf("macOS video helper returned incomplete metadata")
	}
	header := []byte(output[:8])
	size := image.Pt(int(binary.BigEndian.Uint32(header[:4])), int(binary.BigEndian.Uint32(header[4:])))
	return size, []byte(output[8:]), nil
}

func (v *MacOSVideo) set(ctx context.Context, path string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if v.path == path && v.active != nil && v.active.running() {
		return nil
	}
	executable, err := macOSVideoExecutable()
	if err != nil {
		return err
	}
	next, err := startMacOSVideo(ctx, executable, path, v.threshold)
	if err != nil {
		return err
	}
	previous := v.active
	v.path, v.active = path, next
	if previous != nil {
		previous.stop()
	}
	return nil
}

func (v *MacOSVideo) SetCoverage(threshold int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.threshold == threshold {
		return
	}
	v.threshold = threshold
	if v.active != nil && v.active.running() {
		_ = v.active.control.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
		_, _ = v.active.control.Write([]byte{byte(threshold)})
	}
}

func (v *MacOSVideo) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.active != nil {
		v.active.stop()
		v.path, v.active = "", nil
	}
}

type macOSVideoProcess struct {
	command *exec.Cmd
	control *os.File
	done    chan struct{}
}

func startMacOSVideo(ctx context.Context, executable, path string, threshold int) (*macOSVideoProcess, error) {
	input, control, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("open macOS video control: %w", err)
	}
	defer input.Close()
	output, ack, err := os.Pipe()
	if err != nil {
		control.Close()
		return nil, fmt.Errorf("open macOS video acknowledgement: %w", err)
	}
	defer output.Close()
	defer ack.Close()
	cmd := exec.Command(executable, "play-video", path, strconv.Itoa(threshold))
	cmd.Stdin, cmd.Stdout = input, ack
	if err := cmd.Start(); err != nil {
		control.Close()
		return nil, fmt.Errorf("start macOS video renderer: %w", err)
	}
	ack.Close()
	process := &macOSVideoProcess{command: cmd, control: control, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(process.done)
	}()
	accepted := make(chan bool, 1)
	go func() {
		line, err := bufio.NewReaderSize(output, 32).ReadSlice('\n')
		accepted <- err == nil && string(line) == "ready\n"
	}()
	startup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case ready := <-accepted:
		if ready && ctx.Err() == nil && process.running() {
			return process, nil
		}
	case <-startup.Done():
	}
	process.stop()
	if err := startup.Err(); err != nil {
		return nil, fmt.Errorf("macOS video renderer did not acknowledge playback: %w", err)
	}
	return nil, fmt.Errorf("macOS video renderer exited without acknowledging playback")
}

func (p *macOSVideoProcess) running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *macOSVideoProcess) stop() {
	_ = p.control.Close()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-p.done:
	case <-timer.C:
		_ = p.command.Process.Kill()
		<-p.done
	}
}
