package main

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/vadim82/panora/internal/control"
)

const (
	menuPath      = dbus.ObjectPath("/MenuBar")
	menuInterface = "com.canonical.dbusmenu"
)

const (
	rowRoot int32 = iota
	rowState
	rowPrevious
	rowNext
	rowPause
	rowResume
	rowOpen
)

type playbackMenu struct {
	ctx      context.Context
	bus      *dbus.Conn
	socket   string
	instance string
	open     func(context.Context, string) error
	view     atomic.Pointer[menuView]
	busy     atomic.Bool
	opening  atomic.Bool
	token    atomic.Pointer[activationToken]
	refresh  chan struct{}
	events   chan menuEvent
}

type menuEvent struct {
	ctx    context.Context
	sender dbus.Sender
	kind   string
	result chan bool
}

type menuView struct {
	owner string
	state playbackState
}

type playbackState struct {
	label                  string
	previous, next, toggle bool
	paused                 bool
}

func newPlaybackMenu(ctx context.Context, bus *dbus.Conn, socket, instance string, open func(context.Context, string) error) *playbackMenu {
	menu := &playbackMenu{ctx: ctx, bus: bus, socket: socket, instance: instance, open: open,
		refresh: make(chan struct{}, 1), events: make(chan menuEvent)}
	menu.view.Store(&menuView{state: projectStatus(control.Status{}, instance, false)})
	return menu
}

func projectStatus(status control.Status, instance string, applying bool) playbackState {
	if status.InstanceID != instance {
		return playbackState{label: "Panora service unavailable"}
	}
	state := playbackState{paused: status.Paused}
	switch {
	case applying || status.Busy:
		state.label = "Playback action in progress"
	case status.SetupRequired:
		state.label = "Add a wallpaper source in Panora"
	case status.ConfigurationInvalid:
		state.label = "Check Panora settings"
	case status.Uncertain:
		state.label = "Check the last wallpaper change in Panora"
	case status.LastError != nil:
		state.label = "Wallpaper change failed"
	case status.Paused:
		state.label = "Rotation paused"
	default:
		state.label = "Rotation running"
	}
	available := !applying && !status.Busy && !status.SetupRequired
	state.next = available && !status.ConfigurationInvalid
	state.previous = state.next && status.HistoryCursor > 0
	state.toggle = available && !status.Uncertain
	return state
}

func (state playbackState) action(id int32) string {
	switch {
	case id == rowPrevious && state.previous:
		return "previous"
	case id == rowNext && state.next:
		return "next"
	case id == rowPause && state.toggle && !state.paused:
		return "pause"
	case id == rowResume && state.toggle && state.paused:
		return "resume"
	}
	return ""
}

func (menu *playbackMenu) status() control.Status {
	ctx, cancel := context.WithTimeout(menu.ctx, time.Second)
	defer cancel()
	status, _ := control.Request(ctx, menu.socket, "")
	return status
}

// Only the observer publishes views. D-Bus readers get a complete immutable
// view, and clicks recheck the current service before sending an action.
func (menu *playbackMenu) publish(owner string, status control.Status) bool {
	view := menu.view.Load()
	state := projectStatus(status, menu.instance, menu.busy.Load())
	if state == view.state && owner == view.owner {
		return false
	}
	updated := &menuView{owner: owner, state: state}
	menu.view.Store(updated)
	if state != view.state {
		var rows []menuRow
		for _, id := range menuItems[:len(menuItems)-1] {
			rows = append(rows, updated.row(id, nil))
		}
		_ = menu.bus.Emit(menuPath, menuInterface+".ItemsPropertiesUpdated", rows, []removedProperties{})
		return true
	}
	return false
}

func (menu *playbackMenu) requestRefresh() {
	select {
	case menu.refresh <- struct{}{}:
	default:
	}
}

func (menu *playbackMenu) Event(sender dbus.Sender, id int32, event string, _ dbus.Variant, _ uint32) *dbus.Error {
	view := menu.view.Load()
	if view.owner == "" || string(sender) != view.owner || menu.ctx.Err() != nil {
		return nil
	}
	if id == rowRoot && (event == "opened" || event == "closed") {
		menu.lifecycle(sender, event)
		return nil
	}
	if event != "clicked" {
		return nil
	}
	token := menu.token.Swap(nil)
	if id == rowOpen {
		if !menu.opening.CompareAndSwap(false, true) {
			return nil
		}
		defer menu.opening.Store(false)
		var activation string
		if token != nil && token.owner == view.owner && time.Now().Before(token.expires) {
			activation = token.value
		}
		if err := menu.open(menu.ctx, activation); err != nil {
			return failed("Could not open the Panora window")
		}
		return nil
	}
	action := view.state.action(id)
	if action == "" || !menu.busy.CompareAndSwap(false, true) {
		return nil
	}
	menu.requestRefresh()
	defer func() {
		menu.busy.Store(false)
		menu.requestRefresh()
	}()
	status := menu.status()
	if menu.view.Load().owner != view.owner || projectStatus(status, menu.instance, false).action(id) != action {
		return nil
	}
	ctx, cancel := context.WithTimeout(menu.ctx, 28*time.Second)
	defer cancel()
	if _, err := control.RequestInstance(ctx, menu.socket, action, menu.instance); err != nil {
		return failed("Could not confirm the Panora action")
	}
	return nil
}

func (menu *playbackMenu) lifecycle(sender dbus.Sender, kind string) bool {
	ctx, cancel := context.WithTimeout(menu.ctx, 2*time.Second)
	defer cancel()
	event := menuEvent{ctx: ctx, sender: sender, kind: kind, result: make(chan bool, 1)}
	select {
	case menu.events <- event:
	case <-ctx.Done():
		return false
	}
	select {
	case changed := <-event.result:
		return changed
	case <-ctx.Done():
		return false
	}
}

func failed(message string) *dbus.Error { return dbus.MakeFailedError(errors.New(message)) }

type menuRow struct {
	ID         int32
	Properties map[string]dbus.Variant
}

type menuLayout struct {
	ID         int32
	Properties map[string]dbus.Variant
	Children   []dbus.Variant
}

type removedProperties struct {
	ID    int32
	Names []string
}

var menuItems = [...]int32{rowState, rowPrevious, rowNext, rowPause, rowResume, rowOpen}

func (view *menuView) row(id int32, names []string) menuRow {
	label, enabled := "", view.state.action(id) != ""
	properties := make(map[string]dbus.Variant)
	switch id {
	case rowRoot:
		properties["children-display"] = dbus.MakeVariant("submenu")
	case rowState:
		label = view.state.label
	case rowPrevious:
		label = "Previous"
	case rowNext:
		label = "Next"
	case rowPause:
		label = "Pause rotation"
		properties["visible"] = dbus.MakeVariant(!view.state.paused)
	case rowResume:
		label = "Resume rotation"
		properties["visible"] = dbus.MakeVariant(view.state.paused)
	case rowOpen:
		label, enabled = "Open Panora", true
	}
	if label != "" {
		properties["label"] = dbus.MakeVariant(label)
		properties["enabled"] = dbus.MakeVariant(enabled)
	}
	if len(names) > 0 {
		selected := make(map[string]dbus.Variant, len(properties))
		for _, name := range names {
			if value, exists := properties[name]; exists {
				selected[name] = value
			}
		}
		properties = selected
	}
	return menuRow{id, properties}
}

func (menu *playbackMenu) GetLayout(id, depth int32, names []string) (uint32, menuLayout, *dbus.Error) {
	view := menu.view.Load()
	if id < rowRoot || id > rowOpen {
		return 0, menuLayout{}, failed("Unknown Panora menu item")
	}
	row := view.row(id, names)
	layout := menuLayout{ID: row.ID, Properties: row.Properties}
	if id == rowRoot && depth != 0 {
		for _, childID := range menuItems[:] {
			child := view.row(childID, names)
			layout.Children = append(layout.Children, dbus.MakeVariant(menuLayout{ID: child.ID, Properties: child.Properties}))
		}
	}
	return 1, layout, nil
}

func (menu *playbackMenu) GetGroupProperties(ids []int32, names []string) ([]menuRow, *dbus.Error) {
	view := menu.view.Load()
	if len(ids) == 0 {
		ids = append([]int32{rowRoot}, menuItems[:]...)
	}
	rows := make([]menuRow, 0, min(len(ids), int(rowOpen)+1))
	seen := make(map[int32]bool)
	for _, id := range ids {
		if id >= rowRoot && id <= rowOpen && !seen[id] {
			rows = append(rows, view.row(id, names))
			seen[id] = true
		}
	}
	return rows, nil
}

func (menu *playbackMenu) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	row := menu.view.Load().row(id, nil)
	if property, ok := row.Properties[name]; ok {
		return property, nil
	}
	return dbus.Variant{}, failed("Unknown Panora menu property")
}

func (menu *playbackMenu) AboutToShow(sender dbus.Sender, id int32) (bool, *dbus.Error) {
	if owner := menu.view.Load().owner; id != rowRoot || owner == "" || string(sender) != owner {
		return false, nil
	}
	return menu.lifecycle(sender, "about-to-show"), nil
}
