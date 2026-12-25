package playback

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/vadim82/panora/internal/catalog"
	"github.com/vadim82/panora/internal/desktop"
)

const lookaheadSlots = 5

type selectionContext struct {
	exclusions  catalog.ExclusionSet
	backend     string
	localVideo  func(context.Context) bool
	protected   []string
	queued      []playbackChoice
	draw        func(int) int
	speculative bool
}

// selectionContext copies the action-owned inputs needed during selection.
func (s *Service) selectionContext() selectionContext {
	name := s.backend
	var checked, available bool
	return selectionContext{
		exclusions: s.exclusions, backend: name, protected: s.protectedCachePaths(), draw: s.draw,
		localVideo: func(ctx context.Context) bool {
			// Probe once per selection and only when it encounters a video.
			if !checked {
				backend, err := s.resolveBackend(ctx, name)
				available = err == nil && desktop.LocalVideo(ctx, backend).Available
				checked = ctx.Err() == nil
			}
			return available
		},
	}
}

type lookaheadKey struct {
	configRevision    string
	cursorID          string
	exclusionRevision uint64
	backend           string
	theme             themeKey
}

type lookaheadState struct {
	revision uint64
	key      lookaheadKey
	choices  []playbackChoice
	cancel   context.CancelFunc
	done     chan struct{}
}

func (s *Service) currentLookaheadKey(saved []byte) lookaheadKey {
	key := lookaheadKey{configRevision: configRevision(saved), backend: s.backend, exclusionRevision: s.historyPreviewRevision}
	if s.state.Cursor >= 0 {
		key.cursorID = s.state.History[s.state.Cursor].ID
	}
	key.theme = s.theme.key(s.theme.observation.Load())
	return key
}

// StartLookahead starts the background cache warmer. It has no rotation timer
// or desktop authority and joins before Close lets go of the catalog and cache.
func (s *Service) StartLookahead() {
	s.discoveryMu.Lock()
	defer s.discoveryMu.Unlock()
	if s.lookaheadDone != nil || s.ctx.Err() != nil {
		return
	}
	s.lookaheadDone = make(chan struct{})
	go s.runLookahead(s.lookaheadDone)
}

func (s *Service) runLookahead(done chan<- struct{}) {
	defer close(done)
	for s.ctx.Err() == nil {
		s.prepareLookahead()
		select {
		case <-s.ctx.Done():
		case <-s.lookaheadWake:
		}
	}
}

func (s *Service) wakeLookahead() {
	select {
	case s.lookaheadWake <- struct{}{}:
	default:
	}
}

func (s *Service) prepareLookahead() {
	config, _, saved, configErr := ReadConfig(s.request.ConfigPath)
	s.actionMu.snapshot.Lock()
	key := s.currentLookaheadKey(saved)
	slotLimit := min(lookaheadSlots, config.Cache.MaxImages-1)
	state := &s.lookahead
	if key != state.key || len(state.choices) > 0 && (configErr != nil || s.state.Pending != nil) {
		state.key, state.choices = key, nil
		state.revision++
		s.publishStatus()
	}
	if s.ctx.Err() != nil || configErr != nil || s.state.Pending != nil || s.state.Cursor < 0 ||
		!config.HasEnabledInputs() || slotLimit < 1 {
		s.actionMu.snapshot.Unlock()
		return
	}
	selection := s.selectionContext()
	selection.speculative = true
	history := s.state.History
	index := s.state.Cursor
	current := playbackChoice{identity: history[index].Identity, hash: s.currentHash}
	choices := slices.Clone(state.choices)
	ctx, cancel := context.WithTimeout(s.ctx, 12*time.Second)
	ctx = withGeometrySnapshot(ctx)
	done := make(chan struct{})
	state.cancel, state.done = cancel, done
	s.actionMu.snapshot.Unlock()
	defer close(done)
	defer cancel()

	// Verify retained previews under the cache lock before protecting their originals.
	nextIndex := index + 1
	for i, ready := range choices {
		preview, err := readLookaheadPreview(ctx, ready.identity.ImageID, s.Preview)
		if err != nil {
			return
		}
		if !preview.Available {
			choices = choices[:i]
			if !s.publishLookahead(ctx, key, choices) {
				return
			}
			break
		}
		selection.protected = append(selection.protected, ready.path)
		nextIndex = ready.historyIndex + 1
		if ready.historyIndex < 0 {
			nextIndex = len(history)
		}
	}
	var fresh *freshSelection
	ignore := func(string) {}
	for len(choices) < slotLimit && ctx.Err() == nil {
		selection.queued = choices
		var choice playbackChoice
		for nextIndex < len(history) && ctx.Err() == nil {
			entry := history[nextIndex]
			attempt, stop := context.WithTimeout(ctx, 4*time.Second)
			ready, err := s.materializeSelection(attempt, playbackChoice{identity: entry.Identity, sourceID: entry.SourceID, historyIndex: nextIndex}, config, selection)
			stop()
			nextIndex++
			if err == nil {
				choice = ready
				break
			}
		}
		if choice.identity.ImageID == 0 {
			var err *Error
			if fresh == nil {
				fresh, err = s.loadFreshSelection(ctx, config, ignore, selection, current)
				if err != nil {
					return
				}
			}
			choice, err = s.drawFreshChoice(ctx, config, ignore, selection, fresh)
			if err != nil {
				return
			}
		}
		preview, err := readLookaheadPreview(ctx, choice.identity.ImageID, s.Preview)
		if err != nil || !preview.Available {
			return
		}
		choices = append(choices, choice)
		selection.protected = append(selection.protected, choice.path)
		if !s.publishLookahead(ctx, key, choices) {
			return
		}
	}
}

// A panel preview can briefly own the cache lock. Keep warming within the
// current pass instead of requiring a new navigation or discovery wakeup.
func readLookaheadPreview(ctx context.Context, imageID int64, read func(context.Context, int64) (ImagePreview, error)) (ImagePreview, error) {
	for {
		preview, err := read(ctx, imageID)
		var failure *Error
		if !errors.As(err, &failure) || failure.Code != "busy" {
			return preview, err
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ImagePreview{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func (s *Service) publishLookahead(ctx context.Context, key lookaheadKey, choices []playbackChoice) bool {
	_, _, latest, err := ReadConfig(s.request.ConfigPath)
	if s.ctx.Err() != nil || ctx.Err() != nil || err != nil {
		return false
	}
	if !s.actionMu.snapshot.TryLock() {
		// The action owner may itself be waiting for this pass to stop.
		s.wakeLookahead()
		return false
	}
	defer s.actionMu.snapshot.Unlock()
	if s.currentLookaheadKey(latest) != key {
		return false
	}
	state := &s.lookahead
	if !slices.EqualFunc(state.choices, choices, sameLookaheadChoice) {
		if !slices.EqualFunc(state.choices[:min(1, len(state.choices))], choices[:min(1, len(choices))], sameLookaheadChoice) {
			state.revision++
		}
		state.choices = slices.Clone(choices)
		s.publishStatus()
	}
	return true
}

func queuedCandidate(candidate catalog.Candidate, choices []playbackChoice) bool {
	return slices.ContainsFunc(choices, func(choice playbackChoice) bool {
		return candidate.Identity.ImageID == choice.identity.ImageID || candidate.Hash != "" && candidate.Hash == choice.hash
	})
}

// Stop preparation before a navigation can replace the accepted or pending
// path that the worker protected. Callers hold actionMu. The worker only
// tries to reacquire it and always closes done before starting another pass.
func (s *Service) stopLookaheadWork() {
	if s.lookahead.cancel != nil {
		s.lookahead.cancel()
		<-s.lookahead.done
		s.lookahead.cancel, s.lookahead.done = nil, nil
	}
}

// preparedChoiceAt is advisory. Playback tries earlier forward history first
// and revalidates the queued entry before handing its path to the desktop.
func (s *Service) preparedChoiceAt(saved []byte, index int) playbackChoice {
	if len(s.lookahead.choices) > index && s.lookahead.key == s.currentLookaheadKey(saved) {
		return s.lookahead.choices[index]
	}
	return playbackChoice{}
}

func sameLookaheadChoice(a, b playbackChoice) bool {
	return a.identity == b.identity && a.hash == b.hash && a.historyIndex == b.historyIndex
}

func (s *Service) finishLookahead(consumed int) {
	state := &s.lookahead
	state.revision++
	if consumed > 0 {
		// The history window only shifts when a fresh insertion prunes the
		// oldest entry. A retained forward entry cannot follow that insertion.
		state.choices = slices.Delete(state.choices, 0, consumed)
		state.key.cursorID = s.state.History[s.state.Cursor].ID
	} else {
		state.choices = nil
	}
}
