package cli

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/vadim82/panora/internal/control"
)

func waitForDesktopSession(ctx context.Context, limit time.Duration, check func(context.Context) error) error {
	wait, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		err := check(wait)
		if err == nil {
			return nil
		}
		select {
		case <-wait.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		case <-ticker.C:
		}
	}
}

func announceSystemdReady(ctx context.Context, path string) error {
	ready, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if _, err := control.Request(ready, path, ""); err != nil {
		return fmt.Errorf("verify the private control API: %w", err)
	}
	return notifySystemd("READY=1")
}

func notifySystemd(message string) error {
	socket := os.Getenv("NOTIFY_SOCKET")
	if socket == "" {
		return nil
	}
	conn, err := (&net.Dialer{Timeout: 200 * time.Millisecond}).Dial("unixgram", socket)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
	_, err = conn.Write([]byte(message))
	return err
}
