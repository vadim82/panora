package main

/*
#cgo CFLAGS: -x objective-c -fblocks
#cgo LDFLAGS: -framework Cocoa -framework QuartzCore
#include <stdlib.h>
#include "menu.h"
*/
import "C"

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/ui/internal/menubar"
)

func init() { runtime.LockOSThread() }

var actions = make(chan menubar.Action, 1)
var imageActions = make(chan menubar.ImageRequest, 1)
var stops = make(chan struct{}, 1)
var visibility = menubar.NewVisibility()

func main() {
	socket := flag.String("socket", "", "private Panora service socket")
	instance := flag.String("instance", "", "service instance that started this helper")
	flag.Parse()
	if err := run(*socket, *instance); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(socket, instance string) error {
	if socket == "" || C.panoraIsMenuBundle() == 0 {
		return fmt.Errorf("start Panora Menu from its dedicated helper bundle with a private service socket")
	}
	path, err := control.SocketPath(socket)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	session, err := menubar.Connect(ctx, path, instance)
	if err != nil {
		return err
	}
	defer session.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		session.Run(ctx, actions, imageActions, stops, visibility, updateMenu)
		C.panoraQuitMenu()
	}()
	C.panoraRunMenu()
	cancel()
	<-done
	return nil
}

func updateMenu(state menubar.State) {
	message := C.CString(state.Message)
	defer C.free(unsafe.Pointer(message))
	flag := func(value bool) C.int {
		if value {
			return 1
		}
		return 0
	}
	source := C.CString(state.Preview.Source)
	defer C.free(unsafe.Pointer(source))
	title := C.CString(state.Preview.Title)
	defer C.free(unsafe.Pointer(title))
	resolution := C.CString(state.Preview.Resolution)
	defer C.free(unsafe.Pointer(resolution))
	placeholder := C.CString(state.Preview.Placeholder)
	defer C.free(unsafe.Pointer(placeholder))
	acceptedHistory := C.CString(state.Preview.History)
	defer C.free(unsafe.Pointer(acceptedHistory))
	instance := C.CString(state.ImageTarget.Instance)
	defer C.free(unsafe.Pointer(instance))
	history := C.CString(state.ImageTarget.History)
	defer C.free(unsafe.Pointer(history))
	feedback := C.CString(state.ImageFeedback)
	defer C.free(unsafe.Pointer(feedback))
	C.panoraUpdateMenu(message, flag(state.Previous), flag(state.Pause), flag(state.Paused), flag(state.Next), flag(state.Stop),
		C.uint64_t(state.View), title, source, resolution, placeholder, acceptedHistory, C.int64_t(state.Preview.Cursor),
		flag(state.Preview.Loading), flag(state.Busy), unsafe.Pointer(unsafe.SliceData(state.Preview.Data)), C.size_t(len(state.Preview.Data)),
		unsafe.Pointer(unsafe.SliceData(state.PreviousThumbnail)), C.size_t(len(state.PreviousThumbnail)),
		unsafe.Pointer(unsafe.SliceData(state.NextThumbnail)), C.size_t(len(state.NextThumbnail)),
		flag(state.Save), flag(state.Exclude), instance, history, C.int64_t(state.ImageTarget.ImageID), feedback)
}

//export panoraMenuVisibility
func panoraMenuVisibility(open C.int) C.uint64_t {
	return C.uint64_t(visibility.Set(open != 0))
}

//export panoraMenuAction
func panoraMenuAction(value C.int) {
	if value == C.PanoraStop {
		select {
		case stops <- struct{}{}:
		default:
		}
		return
	}
	action := map[C.int]menubar.Action{
		C.PanoraPrevious: menubar.Previous,
		C.PanoraPause:    menubar.Pause,
		C.PanoraResume:   menubar.Resume,
		C.PanoraNext:     menubar.Next,
	}[value]
	if action != "" {
		select {
		case actions <- action:
		default:
		}
	}
}

//export panoraMenuImageAction
func panoraMenuImageAction(tag C.int, view C.uint64_t, instance, history *C.char, imageID C.int64_t) {
	action := menubar.Save
	if tag == C.PanoraExclude {
		action = menubar.Exclude
	}
	request := menubar.ImageRequest{
		View: uint64(view), Action: action,
		Target: menubar.ImageTarget{Instance: C.GoString(instance), History: C.GoString(history), ImageID: int64(imageID)},
	}
	select {
	case imageActions <- request:
	default:
	}
}
