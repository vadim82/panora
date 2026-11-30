// Package menubar is the read-only status and explicit-action client behind the macOS menu.
package menubar

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/filelock"
)

type Action string

const (
	Previous Action = "previous"
	Pause    Action = "pause"
	Resume   Action = "resume"
	Next     Action = "next"
)

func (a Action) navigates() bool { return a == Previous || a == Next }

type State struct {
	Message                             string
	View                                uint64
	Preview                             Preview
	PreviousThumbnail, NextThumbnail    []byte
	Previous, Next, Pause, Paused, Stop bool
	Busy                                bool
	Save, Exclude                       bool
	ImageTarget                         ImageTarget
	ImageFeedback                       string
}

func menuState(status control.Status) State {
	state := State{Stop: true, Paused: status.Paused, Busy: status.Busy}
	navigate := !status.Busy && !status.SetupRequired
	state.Previous, state.Next = navigate && status.HistoryCursor > 0, navigate
	state.Pause = navigate && !status.Uncertain
	switch {
	case status.Busy:
		state.Message = "Panora — operation in progress"
	case status.SetupRequired:
		state.Message = "Panora — add a wallpaper source"
	case status.Uncertain:
		state.Message = "Panora — inspect uncertain wallpaper request"
	case status.LastError != nil:
		state.Message = "Panora — wallpaper change failed"
	case status.Paused:
		state.Message = "Panora — rotation paused"
	default:
		state.Message = "Panora — rotation running"
	}
	return state
}

func (s State) allows(action Action) bool {
	switch action {
	case Previous:
		return s.Previous
	case Next:
		return s.Next
	case Pause:
		return s.Pause && !s.Paused
	case Resume:
		return s.Pause && s.Paused
	default:
		return false
	}
}

type Session struct {
	socket, instance string
	initial          control.Status
	release          func()
}

// Connect requires a live private socket and the instance that launched the
// helper. Acquire the singleton lock before any AppKit initialization.
func Connect(ctx context.Context, socket, instance string) (*Session, error) {
	if instance == "" || len(instance) > 128 {
		return nil, fmt.Errorf("an observed service instance is required")
	}
	session := &Session{socket: socket, instance: instance}
	status, err := session.status(ctx)
	if err != nil {
		return nil, err
	}
	release, err := filelock.Try(socket + ".menu.lock")
	if err != nil {
		return nil, err
	}
	session.initial, session.release = status, release
	return session, nil
}

func (s *Session) Close() { s.release() }

func (s *Session) status(ctx context.Context) (control.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	status, err := control.Request(ctx, s.socket, "")
	if err != nil {
		return control.Status{}, err
	}
	if status.InstanceID != s.instance {
		return control.Status{}, fmt.Errorf("the Panora service changed")
	}
	return status, nil
}

// Run observes a single service. Stop uses a separate channel so an explicit
// shutdown can interrupt a slow playback action. Mutations are never replayed.
func (s *Session) Run(ctx context.Context, actions <-chan Action, images <-chan ImageRequest, stops <-chan struct{}, visibility *Visibility, update func(State)) {
	ctx, cancel := context.WithCancel(ctx)
	var worker sync.WaitGroup
	defer func() {
		cancel()
		worker.Wait()
	}()

	var playback <-chan control.Status
	var imageResult <-chan string
	var imageRequest ImageRequest
	var imageFeedback string
	var playbackAction, feedbackAction Action
	var feedback, feedbackEntry string
	var preview previewRequest
	var neighbors neighborRequest
	current := s.initial
	var view uint64
	reportFailure := func(action Action, message string, status control.Status) {
		if feedbackAction.navigates() && !action.navigates() {
			return
		}
		key, _ := currentPreview(status)
		feedbackAction, feedback, feedbackEntry = action, message, key.history
	}
	publish := func(status control.Status) {
		current = status
		view = visibility.current()
		key, statePreview := currentPreview(status)
		if feedback != "" && key.history != feedbackEntry {
			feedbackAction, feedback = "", ""
		}
		if view%2 == 0 {
			key = previewKey{}
			statePreview = Preview{}
		}
		if preview.view != view || preview.key != key {
			neighbors.reset(ctx, s, visibility, &worker, view, neighborKey{})
			preview.stop()
			preview = previewRequest{view: view, key: key}
			if key.valid() {
				preview.start(ctx, s, visibility, &worker)
			}
		}
		if preview.result != nil {
			statePreview.Placeholder = "Loading preview…"
			statePreview.Loading = true
		}
		statePreview.Data = preview.data
		state := menuState(status)
		state.View, state.Preview = view, statePreview
		var neighborScope neighborKey
		if view%2 != 0 && preview.result == nil && playback == nil && imageResult == nil && feedback == "" {
			neighborScope = neighboringPreviews(status)
		}
		neighbors.reset(ctx, s, visibility, &worker, view, neighborScope)
		state.PreviousThumbnail, state.NextThumbnail = neighbors.previous, neighbors.next
		if view%2 == 1 && imageActionsAvailable(status) {
			state.ImageTarget = imageTarget(status)
			state.Save, state.Exclude = playback == nil && imageResult == nil, playback == nil && imageResult == nil && !status.CurrentExcluded
		}
		if imageRequest.View == view {
			state.ImageFeedback = imageFeedback
		}
		if playback != nil || imageResult != nil {
			state.Busy = true
			state.Previous, state.Next, state.Pause = false, false, false
			state.Message = "Panora — operation in progress"
		} else if feedback != "" {
			state.Message = feedback
		}
		update(state)
	}
	refresh := func() bool {
		status, err := s.status(ctx)
		if err != nil {
			return false
		}
		publish(status)
		return true
	}
	publish(s.initial)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-visibility.changed:
			// Confirm the accepted entry before beginning an open generation.
			// A dismissal cancels its thumbnail request without a socket call.
			if visibility.current()%2 == 0 {
				publish(current)
			} else if !refresh() && imageResult == nil {
				return
			}
		case result := <-preview.result:
			preview.result = nil
			if view != visibility.current() {
				continue
			}
			if result.detached && imageResult == nil {
				return
			}
			preview.data = result.data
			publish(current)
		case thumbnails := <-neighbors.result:
			neighbors.result = nil
			if view != visibility.current() {
				continue
			}
			// Status may have changed while a preview was in flight, even
			// before the next poll. Only publish a matching open generation.
			status, err := s.status(ctx)
			if err != nil {
				return
			}
			if view == visibility.current() && neighboringPreviews(status) == neighbors.key {
				neighbors.previous, neighbors.next = thumbnails.previous, thumbnails.next
			}
			publish(status)
		case <-ticker.C:
			if !refresh() && imageResult == nil {
				return
			}
		case _, open := <-stops:
			if !open {
				stops = nil
				continue
			}
			if ctx.Err() != nil {
				return
			}
			update(State{Message: "Panora — stopping service", View: view})
			// The service signals its companion immediately after flushing
			// the acknowledgement. Give this read time to finish on SIGTERM.
			stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			result, err := control.ShutdownInstance(stopCtx, s.socket, s.instance)
			stopCancel()
			if err == nil && result.Stopping && result.InstanceID == s.instance {
				return
			}
			reportFailure("", "Panora — action could not be confirmed", current)
			if !refresh() {
				return
			}
		case action, open := <-actions:
			if !open {
				return
			}
			if playback != nil || imageResult != nil {
				continue
			}
			status, err := s.status(ctx)
			if err != nil {
				return
			}
			imageFeedback = ""
			if !menuState(status).allows(action) {
				if action.navigates() {
					reportFailure(action, "Panora — wallpaper navigation unavailable", status)
				}
				publish(status)
				continue
			}
			result := make(chan control.Status, 1)
			playback, playbackAction = result, action
			worker.Go(func() {
				response, _ := control.RequestInstance(ctx, s.socket, string(action), s.instance)
				result <- response
			})
			publish(status)
		case request, open := <-images:
			if !open {
				images = nil
				continue
			}
			if request.View%2 == 0 || request.View != visibility.current() ||
				!request.Target.valid() || request.Target.Instance != s.instance ||
				(request.Action != Save && request.Action != Exclude) {
				continue
			}
			if imageResult != nil {
				continue
			}
			imageRequest = request
			switch {
			case playback != nil || current.Busy:
				imageFeedback = imageActionFeedback(request.Action, "busy")
			case request.Target != imageTarget(current) || !imageActionsAvailable(current):
				imageFeedback = imageActionFeedback(request.Action, "current_changed")
			case request.Action == Exclude && current.CurrentExcluded:
				imageFeedback = imageActionFeedback(request.Action, "excluded")
			default:
				result := make(chan string, 1)
				imageResult = result
				if request.Action == Save {
					imageFeedback = "Saving wallpaper…"
				} else {
					imageFeedback = "Excluding wallpaper…"
				}
				worker.Go(func() { result <- s.applyImageAction(ctx, request) })
			}
			if !feedbackAction.navigates() {
				feedbackAction, feedback = "", ""
			}
			publish(current)
		case outcome := <-imageResult:
			imageResult = nil
			imageFeedback = imageActionFeedback(imageRequest.Action, outcome)
			if !refresh() {
				// Keep the result visible until the next poll retires this
				// helper. Disable actions against the unreachable instance.
				view = visibility.current()
				if view == imageRequest.View {
					_, statePreview := currentPreview(current)
					statePreview.Data = preview.data
					update(State{Message: "Panora — service unavailable", View: view,
						Preview: statePreview, ImageFeedback: imageFeedback})
				}
			}
		case result := <-playback:
			playback = nil
			if result.InstanceID == s.instance {
				if playbackAction.navigates() || !feedbackAction.navigates() {
					feedbackAction, feedback = "", ""
				}
				publish(result)
				continue
			}
			reportFailure(playbackAction, "Panora — action could not be confirmed", current)
			if !refresh() {
				return
			}
		}
	}
}
