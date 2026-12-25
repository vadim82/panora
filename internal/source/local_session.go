package source

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"time"
)

// Only the bundled child understands this private, sequential exchange.
// Its lifetime is the refresh attempt, including time spent committing pages.
type localSession struct {
	cancel context.CancelFunc
	in     io.WriteCloser
	out    *bufio.Reader
}

func (c *Client) StartLocalScan(ctx context.Context) (*Client, func(), error) {
	if !c.bundled {
		return c, func() {}, nil
	}
	if c.Manifest.Protocol != Protocol || len(c.Manifest.Command) == 0 || !filepath.IsAbs(c.Manifest.Command[0]) {
		return nil, nil, fmt.Errorf("invalid bundled scan command")
	}
	operation, cancel := context.WithTimeout(ctx, 30*time.Second)
	cmd := exec.CommandContext(operation, c.Manifest.Command[0], c.Manifest.Command[1:]...)
	cmd.Env = append(pluginEnvironment(), "PANORA_LOCAL_SCAN=1")
	configureProcess(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, nil, fmt.Errorf("prepare local scan input: %w", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		_ = in.Close()
		return nil, nil, fmt.Errorf("prepare local scan output: %w", err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, nil, fmt.Errorf("start local scan: %w", err)
	}
	client := *c
	client.scan = &localSession{cancel: cancel, in: in, out: bufio.NewReaderSize(out, MaxResponseBytes)}
	return &client, func() { cancel(); _ = in.Close(); _ = cmd.Wait(); cleanupProcess(cmd) }, nil
}

func (s *localSession) exchange(ctx context.Context, data []byte) ([]byte, error) {
	stop := context.AfterFunc(ctx, s.cancel)
	defer stop()
	if _, err := s.in.Write(append(data, '\n')); err != nil {
		return nil, fmt.Errorf("send local scan request: %w", err)
	}
	line, err := s.out.ReadSlice('\n')
	if err != nil {
		return nil, fmt.Errorf("read local scan response: %w", err)
	}
	return line, nil
}
