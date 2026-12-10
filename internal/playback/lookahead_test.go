package playback

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vadim82/panora/internal/desktop"
	"github.com/vadim82/panora/internal/source"
)

func TestLookaheadPreviewRetriesCacheContention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		preview, err := readLookaheadPreview(t.Context(), 17, func(_ context.Context, id int64) (ImagePreview, error) {
			calls++
			if calls < 3 {
				return ImagePreview{}, &Error{Code: "busy"}
			}
			return ImagePreview{Available: true, ImageID: id}, nil
		})
		if err != nil || !preview.Available || preview.ImageID != 17 || calls != 3 {
			t.Fatalf("preview=%+v err=%v reads=%d, want a warm preview after two busy reads", preview, err, calls)
		}
	})

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		defer cancel()
		calls := 0
		_, err := readLookaheadPreview(ctx, 17, func(context.Context, int64) (ImagePreview, error) {
			calls++
			return ImagePreview{}, &Error{Code: "busy"}
		})
		if !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
			t.Fatalf("err=%v reads=%d, want deadline without another read", err, calls)
		}
	})
}

type lookaheadTestBackend struct {
	started chan struct{}
	finish  chan error
	calls   atomic.Int32
}

func (*lookaheadTestBackend) Probe(context.Context) error { return nil }

func (b *lookaheadTestBackend) SetWallpaper(ctx context.Context, _ string, _ desktop.DisplayOptions) error {
	if b.calls.Add(1) == 1 {
		return nil
	}
	select {
	case b.started <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-b.finish:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func lookaheadFixture(t *testing.T, backend desktop.WallpaperBackend) (*Service, Status) {
	t.Helper()
	s, root := testService(t, backend)
	writeScanImage(t, filepath.Join(root, "b.png"), 3, 2)
	writeScanImage(t, filepath.Join(root, "c.png"), 4, 2)
	return s, act(t, s, "next")
}

func awaitLookahead(t *testing.T, s *Service, ready func(Status) bool) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		status := s.Status()
		if ready(status) {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("lookahead did not reach expected state: %+v", status)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestLookaheadUsesTwoWarmedChoicesAcrossDelayedNext(t *testing.T) {
	backend := &lookaheadTestBackend{started: make(chan struct{}), finish: make(chan error)}
	s, first := lookaheadFixture(t, backend)
	began := time.Now()
	s.StartLookahead()
	ready := awaitLookahead(t, s, func(status Status) bool { return status.PreparedNextImageID != 0 })
	t.Logf("first prepared preview after %v", time.Since(began))
	if !ready.Paused || ready.NextAt != nil || ready.Current.ID != first.Current.ID || ready.HistoryLength != 1 || backend.calls.Load() != 1 {
		t.Fatalf("warmup changed accepted playback: %+v", ready)
	}
	var secondID int64
	awaitLookahead(t, s, func(Status) bool {
		s.actionMu.Lock()
		defer s.actionMu.Unlock()
		if len(s.lookahead.choices) < 2 {
			return false
		}
		secondID = s.lookahead.choices[1].identity.ImageID
		return true
	})
	if secondID == first.Current.ImageID || secondID == ready.PreparedNextImageID {
		t.Fatalf("prepared second slot repeated an existing image: %d", secondID)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		preview, err := s.Preview(t.Context(), secondID)
		var typed *Error
		if errors.As(err, &typed) && typed.Code == "busy" && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		if err != nil || !preview.Available || preview.ImageID != secondID {
			t.Fatalf("second slot not warm before dispatch: %+v %v", preview, err)
		}
		break
	}
	for i, want := range []int64{ready.PreparedNextImageID, secondID} {
		result := make(chan error, 1)
		go func() {
			_, err := s.Action(t.Context(), "next")
			result <- err
		}()
		select {
		case <-backend.started:
		case err := <-result:
			t.Fatalf("Next failed before dispatch: %v", err)
		case <-time.After(time.Second):
			t.Fatal("Next did not reach the setter")
		}
		pending := s.Status()
		if !pending.Busy || pending.PendingImageID != want || pending.HistoryLength != i+1 || pending.Current.ImageID == want {
			t.Fatalf("accepted playback changed before acknowledgement: %+v", pending)
		}
		if _, err := s.Action(t.Context(), "next"); err == nil {
			t.Fatal("another Next dispatched while the setter was pending")
		}
		backend.finish <- nil
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		accepted := s.Status()
		if accepted.Current.ImageID != want || accepted.HistoryLength != i+2 || accepted.PendingImageID != 0 || !accepted.Paused {
			t.Fatalf("unexpected accepted play after dispatch: %+v", accepted)
		}
		if i == 0 && accepted.PreparedNextImageID != secondID {
			t.Fatalf("warmed second slot was not promoted: %+v", accepted)
		}
	}
}

// Reusing the pool must not carry the previous successful slot's provider
// penalty into the next draw. Newly discovered content aliases still count
// only once in the prepared originals.
func TestLookaheadRefillPreservesFreshDrawWeightsAndDistinctContent(t *testing.T) {
	for _, mode := range []string{rotationBalanceSources, rotationShuffleAllImages} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			for i := range 7 {
				writeScanImage(t, filepath.Join(root, fmt.Sprintf("%d.png", i)), 3+i, 2)
			}
			data, err := os.ReadFile(filepath.Join(root, "1.png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "2.png"), data, 0600); err != nil {
				t.Fatal(err)
			}
			s, path, _ := configurationFixture(t, localTOML(root)+"[playback]\nrotation_mode='"+mode+"'\n"+`
[[providers]]
id="wallhaven"
enabled=true
[[providers.searches]]
id="offline"
`)
			s.request.Providers = map[string]source.Provider{"wallhaven": offlineReviewProvider{}}
			s.draw = func(int) int { return 0 }
			act(t, s, "next")
			config, _, err := LoadConfig(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.store.EnsureImage(t.Context(), "wallhaven", "offline", config.InputRevision("wallhaven", "offline"), "", metadataCandidate("extra")); err != nil {
				t.Fatal(err)
			}
			var bounds []int
			s.draw = func(n int) int {
				bounds = append(bounds, n)
				return 0
			}
			s.prepareLookahead()
			want := []int{2, 1, 6, 2, 1, 5}
			if mode == rotationShuffleAllImages {
				want = []int{7, 6}
			}
			if len(bounds) < len(want) || !slices.Equal(bounds[:len(want)], want) {
				t.Fatalf("first two draws have bounds %v, want prefix %v", bounds, want)
			}
			seen := map[string]bool{s.currentHash: true}
			for _, choice := range s.lookahead.choices {
				if choice.hash == "" || seen[choice.hash] {
					t.Fatalf("prepared duplicate content in %+v", choice)
				}
				seen[choice.hash] = true
			}
			if len(s.lookahead.choices) != 5 {
				t.Fatalf("prepared %d distinct originals, want five", len(s.lookahead.choices))
			}
		})
	}
}

func TestLookaheadPrioritizesForwardHistoryAndPreservesAcceptedOnFailure(t *testing.T) {
	backend := &fakeWallpaperBackend{}
	s, first := lookaheadFixture(t, backend)
	second := act(t, s, "next")
	act(t, s, "previous")
	s.StartLookahead()
	ready := awaitLookahead(t, s, func(status Status) bool { return status.PreparedNextImageID != 0 })
	if ready.PreparedNextImageID != second.Current.ImageID || ready.Current.ID != first.Current.ID || ready.HistoryLength != 2 || backend.calls != 3 {
		t.Fatalf("unexpected forward lookahead: %+v", ready)
	}
	backend.err = errors.New("setter rejected")
	failed, err := s.Action(t.Context(), "next")
	if err == nil || !failed.Uncertain || failed.PendingImageID != 0 || failed.PreparedNextImageID != 0 || failed.Current.ID != first.Current.ID || failed.HistoryCursor != 0 ||
		failed.HistoryLength != 2 || backend.calls != 4 {
		t.Fatalf("failure changed accepted playback: %+v %v", failed, err)
	}
}

type gatedLookaheadProvider struct {
	source.Provider
	resolving chan struct{}
	release   chan struct{}
}

func (p gatedLookaheadProvider) Resolve(ctx context.Context, params source.ResolveParams) (source.Resolved, error) {
	select {
	case p.resolving <- struct{}{}:
	default:
	}
	select {
	case <-p.release:
		return p.Provider.Resolve(ctx, params)
	case <-ctx.Done():
		return source.Resolved{}, ctx.Err()
	}
}

type secondLookaheadGate struct {
	gatedLookaheadProvider
	calls atomic.Int32
}

func (p *secondLookaheadGate) Resolve(ctx context.Context, params source.ResolveParams) (source.Resolved, error) {
	if p.calls.Add(1) == 1 {
		return p.Provider.Resolve(ctx, params)
	}
	return p.gatedLookaheadProvider.Resolve(ctx, params)
}

func TestLookaheadAdvertisesFirstWhileSecondIsStalled(t *testing.T) {
	backend := &fakeWallpaperBackend{}
	s, first := lookaheadFixture(t, backend)
	gate := &secondLookaheadGate{gatedLookaheadProvider: gatedLookaheadProvider{
		Provider: s.request.Source, resolving: make(chan struct{}, 1), release: make(chan struct{}),
	}}
	s.request.Source = gate
	s.StartLookahead()
	select {
	case <-gate.resolving:
	case <-time.After(2 * time.Second):
		t.Fatal("second warmup did not start")
	}
	ready := s.Status()
	if ready.PreparedNextImageID == 0 || ready.Current.ID != first.Current.ID {
		t.Fatalf("visible lookahead did not publish before the second slot finished: %+v", ready)
	}
	if preview, err := s.Preview(t.Context(), ready.PreparedNextImageID); err != nil || !preview.Available {
		t.Fatalf("advertised first thumbnail was not readable: %+v %v", preview, err)
	}
	close(gate.release)
	after := awaitLookahead(t, s, func(status Status) bool {
		return status.PreparedBeyond != nil
	})
	if after.PreparedBeyond.ImageID == ready.PreparedNextImageID {
		t.Fatalf("second lookahead duplicated the first: %+v", after)
	}
	if after.PreparedNextImageID != ready.PreparedNextImageID || after.PreparedNextRevision != ready.PreparedNextRevision {
		t.Fatalf("completing the second slot invalidated the visible thumbnail: before=%+v after=%+v", ready, after)
	}
}

func TestLookaheadDiscardsChoiceWhenRulesChangeDuringPreparation(t *testing.T) {
	backend := &fakeWallpaperBackend{}
	s, first := lookaheadFixture(t, backend)
	gate := gatedLookaheadProvider{Provider: s.request.Source, resolving: make(chan struct{}, 1), release: make(chan struct{})}
	s.request.Source = gate
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.prepareLookahead()
	}()
	select {
	case <-gate.resolving:
	case <-time.After(time.Second):
		t.Fatal("warmup did not attempt materialization")
	}
	data, err := os.ReadFile(s.request.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), "min_width = 2", "min_width = 20", 1)
	if updated == string(data) {
		t.Fatal("fixture did not edit rules")
	}
	if err := os.WriteFile(s.request.ConfigPath, []byte(updated), 0600); err != nil {
		t.Fatal(err)
	}
	close(gate.release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("warmup did not finish")
	}
	if status := s.Status(); status.PreparedNextImageID != 0 || status.Current.ID != first.Current.ID || backend.calls != 1 {
		t.Fatalf("stale warmup was published after a rule change: %+v", status)
	}
}
