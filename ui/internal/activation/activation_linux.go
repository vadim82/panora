// Package activation opens the installed window through the desktop application
// activation protocol used by GNOME. The bus starts the app on first use.
package activation

import (
	"context"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	name  = "io.github.vadim82.panora"
	path  = dbus.ObjectPath("/io/github/vadim82/panora")
	iface = "org.freedesktop.Application"
)

func Open(ctx context.Context, bus *dbus.Conn, token string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	platform := map[string]dbus.Variant{}
	if token != "" {
		platform["activation-token"] = dbus.MakeVariant(token)
	}
	return bus.Object(name, path).CallWithContext(ctx, iface+".Activate", 0, platform).Err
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
