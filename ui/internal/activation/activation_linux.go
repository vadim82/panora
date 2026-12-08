// Package activation opens the installed window through the desktop application
// activation protocol used by GNOME. The bus starts the app on first use.
package activation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	name  = "io.github.vadim82.panora"
	path  = dbus.ObjectPath("/io/github/vadim82/panora")
	iface = "org.freedesktop.Application"
)

func Open(ctx context.Context, bus *dbus.Conn, socket, token string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	platform := map[string]dbus.Variant{}
	if token != "" {
		platform["activation-token"] = dbus.MakeVariant(token)
	}
	target := bus.Object(name, path)
	activate := func(flags dbus.Flags) error {
		return target.CallWithContext(ctx, iface+".Activate", flags, platform).Err
	}
	if err := activate(dbus.FlagNoAutoStart); !noOwner(err) {
		return err
	}

	// An already open window from before D-Bus activation still owns the
	// Wails single-instance name. Let it handle a relaunch without starting a
	// process that would exit before claiming the application name.
	wailsID := "wails_app_" + strings.ReplaceAll(WindowIdentity(socket, true), ".", "_")
	wailsName := "org." + wailsID + ".SingleInstance"
	var owner string
	err := bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, wailsName).Store(&owner)
	if noOwner(err) {
		return activate(0)
	}
	if err != nil {
		return err
	}
	// A window that is finishing startup can claim both names between calls.
	if err := activate(dbus.FlagNoAutoStart); !noOwner(err) {
		return err
	}
	legacy := bus.Object(owner, dbus.ObjectPath("/org/"+wailsID+"/SingleInstance"))
	const relaunch = `{"Args":[],"WorkingDirectory":"/"}`
	err = legacy.CallWithContext(ctx, wailsName+".SendMessage", dbus.FlagNoAutoStart, relaunch).Err
	if noOwner(err) {
		return activate(0)
	}
	return err
}

func noOwner(err error) bool {
	var failure dbus.Error
	return errors.As(err, &failure) && (failure.Name == "org.freedesktop.DBus.Error.NameHasNoOwner" ||
		failure.Name == "org.freedesktop.DBus.Error.ServiceUnknown")
}

type application struct {
	present func(string)
}

func (app application) Activate(platform map[string]dbus.Variant) *dbus.Error {
	var token string
	if value, ok := platform["activation-token"]; ok {
		var valid bool
		token, valid = value.Value().(string)
		if !valid || len(token) > 4096 {
			return dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"invalid activation token"})
		}
	}
	app.present(token)
	return nil
}

func Register(bus *dbus.Conn, present func(string)) error {
	if err := bus.Export(application{present}, path, iface); err != nil {
		return err
	}
	reply, err := bus.RequestName(name, dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return fmt.Errorf("another process owns the Panora application name")
	}
	return nil
}
