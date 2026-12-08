package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/ui/internal/activation"
)

const (
	indicatorName       = "io.github.vadim82.panora.Indicator"
	watcherName         = "org.kde.StatusNotifierWatcher"
	watcherPath         = dbus.ObjectPath("/StatusNotifierWatcher")
	watcherOwnerChanged = "org.freedesktop.DBus.NameOwnerChanged"
	openPollInterval    = 2 * time.Second
	maxRegisterDelay    = 30 * time.Second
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

	return selectPresentation(ctx, bus, address, path, instance)
}

// Each presentation owns a separate bus connection. Closing it retires the old
// StatusNotifierItem (or native popup endpoint) before its replacement starts.
func selectPresentation(ctx context.Context, bus *dbus.Conn, address, socket, instance string) error {
	changes := make(chan *dbus.Signal, 8)
	bus.Signal(changes)
	defer bus.RemoveSignal(changes)
	match, cancel := context.WithTimeout(ctx, time.Second)
	err := bus.AddMatchSignalContext(match, dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, panelExtensionName))
	cancel()
	if err != nil {
		return fmt.Errorf("watch the Panora panel extension: %w", err)
	}
	for ctx.Err() == nil {
		owner := nameOwner(ctx, bus, panelExtensionName)
		if owner != "" && owner != nameOwner(ctx, bus, "org.gnome.Shell") {
			owner = ""
		}
		mode, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- present(mode, address, socket, instance, owner) }()
	waitForChange:
		for {
			select {
			case err := <-done:
				stop()
				return err
			case <-ctx.Done():
				break waitForChange
			case <-bus.Context().Done():
				stop()
				<-done
				return errors.New("the indicator lost its session bus")
			case change := <-changes:
				if change != nil && change.Sender == "org.freedesktop.DBus" && change.Name == watcherOwnerChanged &&
					len(change.Body) == 3 && change.Body[0] == panelExtensionName {
					break waitForChange
				}
			}
		}
		stop()
		<-done
	}
	return nil
}

func present(ctx context.Context, address, path, instance, owner string) error {
	bus, err := dbus.Connect(address, dbus.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("connect panel presentation: %w", err)
	}
	defer bus.Close()
	menu := newPlaybackMenu(bus.Context(), bus, path, instance, func(ctx context.Context, token string) error {
		return activation.Open(ctx, bus, path, token)
	})
	if err := claimIndicatorName(ctx, bus); err != nil {
		return err
	}
	waitForFallbackRetirement(ctx, bus)
	if owner != "" {
		panel := &nativePanel{menu: menu, owner: owner}
		if err := bus.Export(panel, panelPath, panelInterface); err != nil {
			return err
		}
		if err := claimName(ctx, bus, panelInterface); err != nil {
			return err
		}
		<-bus.Context().Done()
		return nil
	}
	if err := exportIndicator(bus, menu); err != nil {
		return fmt.Errorf("export the Panora indicator: %w", err)
	}
	return observe(ctx, bus, menu)
}

// Ubuntu AppIndicators keeps a disconnected item's actor during a debounce.
// Wait only for Panora's registered object path before advertising either
// replacement. A missing or incompatible watcher needs no handoff.
func waitForFallbackRetirement(ctx context.Context, bus *dbus.Conn) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	watcher := bus.Object(watcherName, watcherPath)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		var items dbus.Variant
		err := watcher.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get",
			dbus.FlagNoAutoStart, watcherName, "RegisteredStatusNotifierItems").Store(&items)
		if err != nil {
			return
		}
		registered, _ := items.Value().([]string)
		found := false
		for _, item := range registered {
			// Watchers can prefix the registered path with the item's bus name.
			if index := strings.IndexByte(item, '/'); index >= 0 && item[index:] == string(itemPath) {
				found = true
				break
			}
		}
		if !found {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func claimIndicatorName(ctx context.Context, bus *dbus.Conn) error {
	return claimName(ctx, bus, indicatorName)
}

func claimName(ctx context.Context, bus *dbus.Conn, name string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var reply uint32
	err := bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.RequestName", 0,
		name, uint32(dbus.NameFlagDoNotQueue)).Store(&reply)
	if err != nil {
		return fmt.Errorf("claim the Panora indicator name: %w", err)
	}
	if reply != uint32(dbus.RequestNameReplyPrimaryOwner) {
		return errors.New("the session already has a Panora indicator")
	}
	return nil
}

func nameOwner(ctx context.Context, bus *dbus.Conn, name string) string {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var owner string
	_ = bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, name).Store(&owner)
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
	ticker := time.NewTicker(openPollInterval)
	defer ticker.Stop()
	ticker.Stop()
	var owner string
	var openPoll, retry <-chan time.Time
	var registering <-chan *dbus.Call
	var cancelRegistration context.CancelFunc
	registerDelay := time.Second
	stopRegistration := func() {
		if cancelRegistration != nil {
			cancelRegistration()
			cancelRegistration = nil
		}
		registering = nil
	}
	defer stopRegistration()
	register := func() {
		registration, cancel := context.WithTimeout(ctx, 3*time.Second)
		cancelRegistration = cancel
		// GNOME keys a path registration by the sender's unique name. A restart
		// can register before the previous item is retired.
		registering = bus.Object(owner, watcherPath).GoWithContext(registration,
			watcherName+".RegisterStatusNotifierItem", dbus.FlagNoAutoStart, nil, string(itemPath)).Done
	}
	refresh := func() (bool, error) {
		status := menu.status()
		changed := menu.publish(owner, status)
		if status.InstanceID != "" && status.InstanceID != menu.instance {
			return changed, errors.New("the indicator's Panora service was replaced")
		}
		return changed, nil
	}
	setWatcher := func(next string) error {
		stopRegistration()
		ticker.Stop()
		openPoll, retry, owner = nil, nil, next
		registerDelay = time.Second
		menu.token.Store(nil)
		menu.publish("", control.Status{})
		if owner == "" {
			return nil
		}
		if _, err := refresh(); err != nil {
			return err
		}
		register()
		return nil
	}
	if err := setWatcher(nameOwner(ctx, bus, watcherName)); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-bus.Context().Done():
			return errors.New("the indicator lost its session bus")
		case change, open := <-watcherChanges:
			if !open {
				return nil
			}
			if change.Sender != "org.freedesktop.DBus" || change.Name != watcherOwnerChanged || len(change.Body) != 3 || change.Body[0] != watcherName {
				continue
			}
			// Look up the current owner in case signals queued during startup or a
			// rapid restart. A release can invalidate a same-connection registration.
			next := nameOwner(ctx, bus, watcherName)
			if next != owner || change.Body[1] == owner {
				if err := setWatcher(next); err != nil {
					return err
				}
			}
		case call := <-registering:
			stopRegistration()
			if call.Err != nil {
				retry = time.After(registerDelay)
				registerDelay = min(2*registerDelay, maxRegisterDelay)
			}
		case <-retry:
			retry = nil
			register()
		case event := <-menu.events:
			if string(event.sender) != owner || event.ctx.Err() != nil {
				event.result <- false
				continue
			}
			var changed bool
			switch event.kind {
			case "opened":
				ticker.Reset(openPollInterval)
				openPoll = ticker.C
			case "closed":
				ticker.Stop()
				openPoll = nil
			case "about-to-show":
				var err error
				changed, err = refresh()
				if err != nil {
					event.result <- changed
					return err
				}
			}
			event.result <- changed
		case <-openPoll:
			if _, err := refresh(); err != nil {
				return err
			}
		case <-menu.refresh:
			if openPoll != nil {
				if _, err := refresh(); err != nil {
					return err
				}
			}
		}
	}
}
