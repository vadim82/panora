package main

import (
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	itemPath      = dbus.ObjectPath("/io/github/vadim82/panora/StatusNotifierItem")
	itemInterface = "org.kde.StatusNotifierItem"
)

type activationToken struct {
	value   string
	owner   string
	expires time.Time
}

type indicatorActivation struct{ menu *playbackMenu }

func (item indicatorActivation) ProvideXdgActivationToken(sender dbus.Sender, value string) *dbus.Error {
	if owner := item.menu.view.Load().owner; owner != "" && owner == string(sender) && len(value) <= 4096 {
		item.menu.token.Store(&activationToken{value: value, owner: owner, expires: time.Now().Add(3 * time.Second)})
	}
	return nil
}

func exportIndicator(bus *dbus.Conn, menu *playbackMenu) error {
	itemProperties := map[string]*prop.Prop{
		"Category":           {Value: "ApplicationStatus"},
		"Id":                 {Value: "panora"},
		"Title":              {Value: "Panora"},
		"Status":             {Value: "Active"},
		"IconName":           {Value: "panora"},
		"IconAccessibleDesc": {Value: "Panora wallpaper controls"},
		"ItemIsMenu":         {Value: true},
		"Menu":               {Value: menuPath},
	}
	activation := indicatorActivation{menu}
	if err := bus.Export(activation, itemPath, itemInterface); err != nil {
		return err
	}
	itemInfo := introspect.Interface{Name: itemInterface, Methods: introspect.Methods(activation)}
	if err := exportObject(bus, itemPath, itemInfo, itemProperties); err != nil {
		return err
	}
	if err := bus.Export(menu, menuPath, menuInterface); err != nil {
		return err
	}
	return exportObject(bus, menuPath, introspect.Interface{
		Name:    menuInterface,
		Methods: introspect.Methods(menu),
		Signals: []introspect.Signal{{Name: "ItemsPropertiesUpdated", Args: []introspect.Arg{
			{Name: "updatedProps", Type: "a(ia{sv})"},
			{Name: "removedProps", Type: "a(ias)"},
		}}},
	}, map[string]*prop.Prop{
		"Version":       {Value: uint32(4)},
		"TextDirection": {Value: "ltr"},
		"Status":        {Value: "normal"},
		"IconThemePath": {Value: []string{}},
	})
}

func exportObject(bus *dbus.Conn, path dbus.ObjectPath, iface introspect.Interface, props map[string]*prop.Prop) error {
	properties, err := prop.Export(bus, path, prop.Map{iface.Name: props})
	if err != nil {
		return err
	}
	iface.Properties = properties.Introspection(iface.Name)
	node := &introspect.Node{Name: string(path), Interfaces: []introspect.Interface{iface, prop.IntrospectData}}
	return bus.Export(introspect.NewIntrospectable(node), path, "org.freedesktop.DBus.Introspectable")
}
