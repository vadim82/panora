package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/vadim82/panora/internal/control"
)

const (
	indicatorName = "io.github.vadim82.panora.Indicator"
	watcherName   = "org.kde.StatusNotifierWatcher"
	watcherPath   = dbus.ObjectPath("/StatusNotifierWatcher")
)

func main() {
	socket := flag.String("socket", "", "private Panora service socket")
	instance := flag.String("instance", "", "service instance that started this helper")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, *socket, *instance); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, socket, instance string) error {
	if socket == "" || instance == "" || len(instance) > 128 {
		return errors.New("the indicator requires a private Panora service socket and instance")
	}
	path, err := control.SocketPath(socket)
	if err != nil {
		return err
	}
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if address == "" {
		return errors.New("the indicator requires an existing session bus")
	}
	bus, err := dbus.Connect(address, dbus.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("connect to the session bus: %w", err)
	}
	defer bus.Close()

	menu := newPlaybackMenu(bus.Context(), bus, path, instance, openPanora)
	if err := exportIndicator(bus, menu); err != nil {
		return fmt.Errorf("export the Panora indicator: %w", err)
	}
	if err := claimIndicatorName(ctx, bus); err != nil {
		return err
	}
	return observe(ctx, bus, menu)
}

func claimIndicatorName(ctx context.Context, bus *dbus.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var reply uint32
	err := bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.RequestName", 0,
		indicatorName, uint32(dbus.NameFlagDoNotQueue)).Store(&reply)
	if err != nil {
		return fmt.Errorf("claim the Panora indicator name: %w", err)
	}
	if reply != uint32(dbus.RequestNameReplyPrimaryOwner) {
		return errors.New("the session already has a Panora indicator")
	}
	return nil
}

func watcherOwner(ctx context.Context, bus *dbus.Conn) string {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var owner string
	_ = bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, watcherName).Store(&owner)
	return owner
}

func observe(ctx context.Context, bus *dbus.Conn, menu *playbackMenu) error {
	watcherChanges := make(chan *dbus.Signal, 4)
	bus.Signal(watcherChanges)
	defer bus.RemoveSignal(watcherChanges)
	match, cancel := context.WithTimeout(ctx, time.Second)
	err := bus.AddMatchSignalContext(match, dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, watcherName))
	cancel()
	if err != nil {
		return fmt.Errorf("watch AppIndicator availability: %w", err)
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var registered string
	for {
		owner := watcherOwner(ctx, bus)
		if owner == "" {
			registered = ""
			menu.publish("", control.Status{})
		} else {
			status := menu.status()
			if status.InstanceID != "" && status.InstanceID != menu.instance {
				return errors.New("the indicator's Panora service was replaced")
			}
			menu.publish(owner, status)
			if registered != owner {
				registration, cancel := context.WithTimeout(ctx, 3*time.Second)
				// GNOME keys a path registration by the sender's unique name.
				// A restart can register before the previous item is retired.
				err := bus.Object(owner, watcherPath).CallWithContext(registration,
					watcherName+".RegisterStatusNotifierItem", dbus.FlagNoAutoStart, string(itemPath)).Err
				cancel()
				if err == nil {
					registered = owner
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-bus.Context().Done():
			return errors.New("the indicator lost its session bus")
		case change, open := <-watcherChanges:
			if !open {
				return nil
			}
			// GNOME can disable and re-enable the extension on the same bus
			// connection. A watcher can lose and regain the same unique owner.
			if change.Name == "org.freedesktop.DBus.NameOwnerChanged" && len(change.Body) == 3 && change.Body[0] == watcherName {
				if change.Body[1] == registered {
					registered = ""
				}
			}
		case <-ticker.C:
		case <-menu.refresh:
		}
	}
}

func openPanora(ctx context.Context, activationToken string) error {
	// The user manager launches the window outside panora.service, so stopping
	// or restarting playback leaves a window opened from the panel intact.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	args := []string{"--user", "--quiet", "--collect", "--slice=app.slice",
		"--property=Type=exec", "--property=PartOf=graphical-session.target"}
	if activationToken != "" {
		args = append(args, "--setenv=XDG_ACTIVATION_TOKEN")
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/systemd-run", append(args, "/usr/bin/panora-ui")...)
	if activationToken != "" {
		cmd.Env = append(cmd.Environ(), "XDG_ACTIVATION_TOKEN="+activationToken)
	}
	return cmd.Run()
}
