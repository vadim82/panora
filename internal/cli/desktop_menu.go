package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func installedDesktopMenu(menu, socket string, log io.Writer) func(context.Context, string) {
	if menu == "" {
		return nil
	}
	return func(ctx context.Context, instance string) {
		info, err := os.Lstat(menu)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			fmt.Fprintln(log, "Panora desktop controls helper is missing or not executable. Reinstall Panora.")
			return
		}
		runDesktopMenu(ctx, menu, socket, instance, log)
	}
}

func runDesktopMenu(ctx context.Context, executable, socket, instance string, log io.Writer) {
	delay := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		child := exec.CommandContext(ctx, executable, "--socket", socket, "--instance", instance)
		// No terminal input or output is inherited. Join the owned helper even
		// if it cannot process a graceful termination.
		child.Cancel = func() error { return child.Process.Signal(syscall.SIGTERM) }
		child.WaitDelay = 2 * time.Second
		err := child.Run()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			fmt.Fprintln(log, "Panora desktop controls helper exited before the service. Retrying.")
		}
		if time.Since(started) >= 30*time.Second {
			delay = time.Second
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(2*delay, 15*time.Second)
	}
}
