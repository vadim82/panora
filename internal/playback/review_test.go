package playback

import (
	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vadim82/panora/internal/desktop"
	"github.com/vadim82/panora/internal/source"
	"github.com/vadim82/panora/internal/sources/local"
)

func TestRemoteSelectionSkipsKnownMismatches(t *testing.T) {
	s, _, _ := configurationFixture(t, `version=1
[filters]
min_width=1
min_height=1
ratio="16:9"
[[providers]]
id="sample"
enabled=true
[[providers.inputs]]
id="demo"
settings_json='{}'
`)
	s.request.Providers = map[string]source.Provider{"sample": local.Provider{}}
	config, _, err := LoadConfig(s.request.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 32; i++ {
		c := metadataCandidate(fmt.Sprint(i))
		c.Content = nil
		c.Dimensions = &source.Dimensions{Width: 1920, Height: 1920}
		if i == 32 {
			c.Dimensions.Height = 1080
		}
		if _, err := s.store.EnsureImage(t.Context(), "sample", "demo", config.InputRevision("sample", "demo"), "", c); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{rotationBalanceSources, rotationShuffleAllImages} {
		config.Playback.RotationMode = mode
		pools, err := s.candidatePools(t.Context(), config, 33, func(string) {})
		if err != nil || len(pools) != 1 || len(pools[0].inputs[0]) != 1 || pools[0].inputs[0][0].Candidate.ID != "32" {
			t.Fatalf("%s: %v %v", mode, pools, err)
		}
	}
}

func TestHistoryReleasesPlaybackAndGeometryIsScoped(t *testing.T) {
	root := t.TempDir()
	for i := range 6 {
		writeScanImage(t, filepath.Join(root, fmt.Sprintf("%d.png", i)), 64+i*16, 36+i*9)
	}
	s, _, backend := configurationFixture(t, localTOML(root)+"[filters]\nratio='monitor'\nmin_width=1\nmin_height=1\n")
	refreshForTest(t, s)
	var calls atomic.Int32
	gate := make(chan struct{})
	var block, change atomic.Bool
	s.request.InspectCapabilities = func(ctx context.Context, name string) (desktop.Capabilities, error) {
		n := calls.Add(1)
		if block.CompareAndSwap(true, false) {
			gate <- struct{}{}
			select {
			case <-ctx.Done():
				return desktop.Capabilities{}, ctx.Err()
			case <-gate:
			}
		}
		if change.Load() && n == 2 {
			return knownMonitorCapabilities(name, 100, 100), nil
		}
		return knownMonitorCapabilities(name, 1920, 1080), nil
	}
	check := func(want int32) {
		t.Helper()
		if n := calls.Swap(0); n != want {
			t.Fatalf("got %d probes, want %d", n, want)
		}
	}
	act(t, s, "next")
	check(2)
	history := func() chan error {
		block.Store(true)
		done := make(chan error, 1)
		go func() { _, err := s.History(t.Context(), "", 10); done <- err }()
		select {
		case <-gate:
		case <-time.After(time.Second):
			t.Fatal("history stalled")
		}
		check(1)
		return done
	}
	done := history()
	s.prepareLookahead()
	check(1)
	if len(s.lookahead.choices) != 5 {
		t.Fatal("refill lost")
	}
	act(t, s, "next")
	check(2)
	close(gate)
	requireConfigError(t, <-done, "busy")
	change.Store(true)
	_, err := s.Action(t.Context(), "next")
	requireConfigError(t, err, "rule_unavailable")
	if backend.calls.Load() != 2 {
		t.Fatal("dispatched stale geometry")
	}
	check(2)
	gate = make(chan struct{})
	done = history()
	s.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("history survived shutdown")
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown failed to cancel history")
	}
}

func TestPreviousSharesGeometryAcrossSkippedHistory(t *testing.T) {
	root := t.TempDir()
	for i := range 2 {
		writeScanImage(t, filepath.Join(root, fmt.Sprintf("%d.png", i)), 64+i*16, 36+i*9)
	}
	s, _, _ := configurationFixture(t, localTOML(root)+"[filters]\nratio='monitor'\nmin_width=1\nmin_height=1\n")
	probes := 0
	size := 1920
	s.request.InspectCapabilities = func(_ context.Context, name string) (desktop.Capabilities, error) {
		probes++
		return knownMonitorCapabilities(name, size, 1080), nil
	}
	refreshForTest(t, s)
	for range 10 {
		act(t, s, "next")
	}
	probes, size = 0, 1080
	_, err := s.Action(t.Context(), "previous")
	requireConfigError(t, err, "no_previous")
	if probes != 1 || len(s.warnings) != 9 {
		t.Fatalf("got %d probes, %d warnings", probes, len(s.warnings))
	}
}

func TestActionAdmissionDuringSnapshot(t *testing.T) {
	var lock actionLock
	lock.snapshot.Lock()
	acquired := make(chan bool, 1)
	// Probing mutation with TryLock here could itself deny the worker
	// admission. Keep the snapshot held briefly without touching mutation.
	started := make(chan struct{})
	go func() {
		close(started)
		acquired <- lock.TryLock()
	}()
	<-started
	select {
	case <-acquired:
		t.Fatal("snapshot must defer admission briefly")
	case <-time.After(time.Millisecond):
	}
	lock.snapshot.Unlock()
	if !<-acquired {
		t.Fatal("publication was mistaken for a mutation")
	}
	if lock.TryLock() {
		t.Fatal("accepted competing mutation")
	}
	lock.Unlock()
}
