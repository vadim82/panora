package main

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
	"github.com/vadim82/panora/internal/shellview"
)

const (
	panelExtensionName = "io.github.vadim82.panora.PanelExtension"
	panelInterface     = "io.github.vadim82.panora.Panel1"
	panelPath          = dbus.ObjectPath("/io/github/vadim82/panora/Panel")
)

type nativePanel struct {
	menu            *playbackMenu
	owner           string
	mu              sync.Mutex
	closed, reading uint32
	cancel          context.CancelFunc
}

func (p *nativePanel) EndView(sender dbus.Sender, view uint32) *dbus.Error {
	if string(sender) != p.owner {
		return failed("Unknown panel owner")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = max(p.closed, view)
	if p.cancel != nil && p.reading <= view {
		p.cancel()
	}
	return nil
}

func (p *nativePanel) Snapshot(sender dbus.Sender, view uint32, previews bool) (string, *dbus.Error) {
	if string(sender) != p.owner {
		return "", failed("Unknown panel owner")
	}
	p.mu.Lock()
	if view <= p.closed || (p.cancel != nil && view <= p.reading) {
		p.mu.Unlock()
		return "", failed("Panel snapshot unavailable")
	}
	if p.cancel != nil {
		p.cancel()
	}
	ctx, cancel := context.WithCancel(p.menu.ctx)
	p.reading, p.cancel = view, cancel
	p.mu.Unlock()
	defer func() {
		cancel()
		p.mu.Lock()
		if p.reading == view {
			p.cancel = nil
		}
		p.mu.Unlock()
	}()

	snapshot := shellview.Read(ctx, p.menu.socket, previews, previews)
	if ctx.Err() != nil || snapshot.InstanceID != p.menu.instance {
		return "", failed("Panora service unavailable")
	}
	result, err := json.Marshal(snapshot)
	if err != nil {
		return "", failed("Panel snapshot unavailable")
	}
	return string(result), nil
}

func (p *nativePanel) Action(sender dbus.Sender, action, instance, history, image string) (string, *dbus.Error) {
	if string(sender) != p.owner || instance != p.menu.instance {
		return "instance_changed", nil
	}
	if !p.menu.busy.CompareAndSwap(false, true) {
		return "busy", nil
	}
	defer p.menu.busy.Store(false)
	ctx, cancel := context.WithTimeout(p.menu.ctx, 28*time.Second)
	defer cancel()
	if action == "save" || action == "exclude" {
		id, err := strconv.ParseInt(image, 10, 64)
		if err != nil {
			return "current_changed", nil
		}
		return control.ApplyShellImageAction(ctx, p.menu.socket, action, instance, playback.HistoryReference{ID: history, ImageID: id}), nil
	}
	state := projectStatus(p.menu.status(), instance, false)
	for _, row := range []int32{rowPrevious, rowNext, rowPause, rowResume} {
		if action != "" && state.action(row) == action {
			if _, err := control.RequestInstance(ctx, p.menu.socket, action, instance); err != nil {
				return "unconfirmed", nil
			}
			return "applied", nil
		}
	}
	return "unavailable", nil
}

func (p *nativePanel) Open(sender dbus.Sender, token string) *dbus.Error {
	if string(sender) != p.owner || len(token) > 4096 || !p.menu.opening.CompareAndSwap(false, true) {
		return failed("Panel activation unavailable")
	}
	defer p.menu.opening.Store(false)
	if err := p.menu.open(p.menu.ctx, token); err != nil {
		return failed("Could not open the Panora window")
	}
	return nil
}
