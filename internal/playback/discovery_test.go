package playback

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vadim82/panora/internal/catalog"
	"github.com/vadim82/panora/internal/source"
	"github.com/vadim82/panora/internal/sources/local"
)

func awaitCondition(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition did not become true")
}

func TestBackgroundDiscoveryLeavesPlaybackAvailableAndCloseJoinsJobs(t *testing.T) {
	service, _ := testService(t, &fakeWallpaperBackend{})
	refreshForTest(t, service)
	started, stopped := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	service.request.Source = changedProvider{listing: func(ctx context.Context, _ source.DiscoverParams) (source.Page, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-ctx.Done()
		close(stopped)
		return source.Page{}, ctx.Err()
	}}
	service.StartDiscovery()
	service.StartDiscovery()
	<-started
	if status := service.Status(); !status.Refreshing || status.Busy {
		t.Fatalf("discovery held action ownership: %+v", status)
	}
	for _, action := range []string{"resume", "pause", "next"} {
		if _, err := service.Action(t.Context(), action); err != nil {
			t.Fatalf("%s blocked behind discovery: %v", action, err)
		}
	}
	if status := service.Status(); status.HistoryLength != 1 || status.Busy {
		t.Fatalf("playback did not progress: %+v", status)
	}
	service.Close()
	select {
	case <-stopped:
	default:
		t.Fatal("Close returned before discovery stopped")
	}
	if calls.Load() != 1 {
		t.Fatalf("duplicate discovery coordinators: %d", calls.Load())
	}
}

func TestColdCatalogReportsPendingAndRotationStartsAfterDiscovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service, _ := testService(t, &fakeWallpaperBackend{})
		started, release := make(chan struct{}), make(chan struct{})
		service.request.Source = changedProvider{listing: func(ctx context.Context, p source.DiscoverParams) (source.Page, error) {
			close(started)
			select {
			case <-release:
				return (local.Provider{}).Discover(ctx, p)
			case <-ctx.Done():
				return source.Page{}, ctx.Err()
			}
		}}
		service.StartDiscovery()
		<-started
		status, err := service.Action(t.Context(), "next")
		typed, ok := err.(*Error)
		if !ok || typed.Code != "discovery_pending" || status.HistoryLength != 0 || status.Uncertain {
			t.Fatalf("cold catalog was not pending: %+v %v", status, err)
		}
		if _, err := service.Action(t.Context(), "resume"); err != nil {
			t.Fatal(err)
		}
		// Force an initial automatic attempt, matching an unpaused first startup.
		service.actionMu.Lock()
		service.nextAt = time.Now()
		service.publishStatus()
		service.actionMu.Unlock()
		done := make(chan struct{})
		go func() { defer close(done); service.Run(nil) }()
		awaitCondition(t, func() bool {
			status := service.Status()
			return status.LastError != nil && status.LastError.Code == "discovery_pending"
		})
		close(release)
		defer func() {
			if t.Failed() {
				t.Logf("final playback status: %+v", service.Status())
			}
		}()
		awaitCondition(t, func() bool { return service.Status().HistoryLength == 1 })
		service.Close()
		<-done
	})
}

func TestChangedInputRejectsInFlightDiscoveryPage(t *testing.T) {
	service, root := testService(t, &fakeWallpaperBackend{})
	config, _, err := LoadConfig(service.request.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	service.request.Source = changedProvider{listing: func(ctx context.Context, p source.DiscoverParams) (source.Page, error) {
		page, err := (local.Provider{}).Discover(ctx, p)
		close(started)
		<-release
		return page, err
	}}
	result := make(chan []string, 1)
	go func() { result <- service.refreshCandidates(t.Context(), config) }()
	<-started
	data, err := os.ReadFile(service.request.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	nextRoot := t.TempDir()
	data = []byte(strings.Replace(string(data), root, nextRoot, 1))
	if err := os.WriteFile(service.request.ConfigPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	close(release)
	if warnings := <-result; len(warnings) == 0 {
		t.Fatal("stale page was accepted")
	}
	p := config.Providers[0]
	candidates, err := service.store.Candidates(t.Context(), p.ID, p.Folders[0].ID, config.InputRevision(p.ID, p.Folders[0].ID), maxCatalogCandidates)
	if err != nil || len(candidates) != 0 {
		t.Fatalf("stale input enrolled candidates: %+v %v", candidates, err)
	}
}

func TestLocalDiscoveryCommitsWhenHeaderBudgetIsUnavailable(t *testing.T) {
	s, _ := testService(t, &fakeWallpaperBackend{})
	config, _, err := LoadConfig(s.request.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	provider := config.Providers[0]
	input := providerInputs(provider, config.Filters.MaxDepth, sourceDefaultRules(config))[0]
	ctx, cancel := context.WithTimeout(t.Context(), 450*time.Millisecond)
	defer cancel()
	counts, err := s.refreshInputCounts(ctx, provider, input, 1)
	if err != nil || counts.Pages != 1 || counts.Inspected != 3 {
		t.Fatalf("discovery did not commit the page: %+v %v", counts, err)
	}
	rows, err := s.store.Candidates(t.Context(), provider.ID, input.id, input.revision, 10)
	if err != nil || len(rows) != 3 || rows[0].Candidate.Dimensions != nil {
		t.Fatalf("candidates should survive with unknown dimensions: %v %v", rows, err)
	}
}

// Explicit fixture discovery uses the same per-input operation as the coordinator.
func (s *Service) refreshCandidates(ctx context.Context, config Config) []string {
	warnings := []string{}
	for _, p := range config.Providers {
		if !p.Enabled {
			continue
		}
		for _, input := range providerInputs(p, config.Filters.MaxDepth, sourceDefaultRules(config)) {
			if input.disabled {
				continue
			}
			if _, err := s.refreshInputCounts(ctx, p, input, maxDiscoveryPages); err != nil {
				warnings = append(warnings, err.Error())
			}
		}
	}
	return warnings
}

func TestDiscoveryRunsOnlyOnDemandAfterStartup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, root := testService(t, &fakeWallpaperBackend{})
		s.interval = 10 * time.Second
		body := localTOML(root) + "refresh_interval='1s'\n"
		if err := os.WriteFile(s.request.ConfigPath, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		var calls atomic.Int32
		s.request.Source = changedProvider{listing: func(context.Context, source.DiscoverParams) (source.Page, error) {
			calls.Add(1)
			return source.Page{Candidates: []source.Candidate{}, NextCursor: json.RawMessage("null")}, nil
		}}
		s.StartDiscovery()
		synctest.Wait()
		if calls.Load() != 1 || !s.Status().Paused {
			t.Fatalf("startup while paused: calls=%d", calls.Load())
		}
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatal("legacy interval triggered discovery while idle")
		}
		_, _ = s.Action(t.Context(), "next")
		synctest.Wait()
		if calls.Load() != 2 {
			t.Fatalf("manual Next did not request discovery: %d", calls.Load())
		}
		for range 4 {
			_, _ = s.Action(t.Context(), "next")
		}
		synctest.Wait()
		if calls.Load() != 2 {
			t.Fatalf("rapid Next requests repeated discovery: %d", calls.Load())
		}
		s.Close()
	})
}

func TestScheduledPlaybackRequestsDiscoveryOnlyForItsSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, root := testService(t, &fakeWallpaperBackend{})
		s.interval = 10 * time.Second
		s.draw = func(int) int { return 0 }
		body := localTOML(root) + "[[providers]]\nid='wallhaven'\nenabled=true\n[[providers.searches]]\nid='remote'\nquery='nature'\n"
		if err := os.WriteFile(s.request.ConfigPath, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		var localCalls, remoteCalls atomic.Int32
		s.request.Source = changedProvider{listing: func(ctx context.Context, p source.DiscoverParams) (source.Page, error) {
			localCalls.Add(1)
			return (local.Provider{}).Discover(ctx, p)
		}}
		s.request.Providers = map[string]source.Provider{"wallhaven": metadataProvider{changedProvider{listing: func(context.Context, source.DiscoverParams) (source.Page, error) {
			remoteCalls.Add(1)
			return source.Page{Candidates: []source.Candidate{metadataCandidate("healthy")}, NextCursor: json.RawMessage("null")}, nil
		}}}}
		s.StartDiscovery()
		synctest.Wait()
		if localCalls.Load() != 1 || remoteCalls.Load() != 1 {
			t.Fatal("startup did not check both sources")
		}
		if _, err := s.Action(t.Context(), "resume"); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { defer close(done); s.Run(nil) }()
		time.Sleep(s.interval + time.Second)
		synctest.Wait()
		if localCalls.Load() != 2 || remoteCalls.Load() != 1 || s.Status().HistoryLength != 1 {
			t.Fatalf("scheduled change queried unselected inputs or was missed: local=%d remote=%d history=%d", localCalls.Load(), remoteCalls.Load(), s.Status().HistoryLength)
		}
		s.Close()
		<-done
	})
}

func TestReconcileDiscoveryCoalescesDeadlinesAndCancelsObsoleteJobs(t *testing.T) {
	config, _, err := LoadConfig(writeConfigBody(t, localTOML(t.TempDir())))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	jobs := map[string]*discoverySchedule{}
	reconcileDiscovery(jobs, projectDiscovery(config), now)
	first := jobs["local/home"]
	first.next = time.Time{}
	reconcileDiscovery(jobs, projectDiscovery(config), now.Add(24*time.Hour))
	if len(jobs) != 1 || jobs["local/home"] != first || !first.next.IsZero() {
		t.Fatal("missed intervals created extra jobs or reset deadline")
	}
	ctx, cancel := context.WithCancel(t.Context())
	first.cancel = cancel
	config.Filters.MaxDepth++
	reconcileDiscovery(jobs, projectDiscovery(config), now)
	if ctx.Err() == nil || jobs["local/home"] == first {
		t.Fatal("obsolete revision not canceled/replaced")
	}
	ctx, cancel = context.WithCancel(t.Context())
	jobs["local/home"].cancel = cancel
	config.Providers[0].Enabled = false
	reconcileDiscovery(jobs, projectDiscovery(config), now)
	if ctx.Err() == nil || len(jobs) != 0 {
		t.Fatal("disabled input retained")
	}
}

func TestDiscoveryCapacityAndCoalescingWithControlledTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, root := testService(t, &fakeWallpaperBackend{})
		body := localTOML(root) + "refresh_interval='1s'\n"
		for i := 0; i < 8; i++ {
			body += fmt.Sprintf("[[providers.folders]]\nid='folder%d'\npath=%q\nrefresh_interval='1s'\n", i, root)
		}
		body += "[[providers]]\nid='wallhaven'\nenabled=true\n[[providers.searches]]\nid='remote'\nquery='nature'\n"
		if err := os.WriteFile(s.request.ConfigPath, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		var localCalls, active, maximum, remoteCalls atomic.Int32
		s.request.Source = changedProvider{listing: func(ctx context.Context, _ source.DiscoverParams) (source.Page, error) {
			localCalls.Add(1)
			n := active.Add(1)
			defer active.Add(-1)
			for old := maximum.Load(); n > old && !maximum.CompareAndSwap(old, n); old = maximum.Load() {
			}
			<-ctx.Done()
			return source.Page{}, ctx.Err()
		}}
		s.request.Providers = map[string]source.Provider{"wallhaven": metadataProvider{changedProvider{listing: func(context.Context, source.DiscoverParams) (source.Page, error) {
			remoteCalls.Add(1)
			return source.Page{Candidates: []source.Candidate{}, NextCursor: json.RawMessage("null")}, nil
		}}}}
		s.StartDiscovery()
		synctest.Wait()
		if remoteCalls.Load() != 1 || localCalls.Load() != 1 {
			t.Fatal("independent remote/local dispatch failed")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if localCalls.Load() != 1 {
			t.Fatal("duplicate job while input active")
		}
		time.Sleep(28 * time.Second)
		synctest.Wait()
		if maximum.Load() != 1 || localCalls.Load() > 11 {
			t.Fatalf("unbounded or catch-up jobs: max=%d calls=%d", maximum.Load(), localCalls.Load())
		}
		s.Close()
		if active.Load() != 0 {
			t.Fatal("shutdown did not join workers")
		}
	})
}

const remoteSearchFixture = "[[providers]]\nid='wallhaven'\nenabled=true\n[[providers.searches]]\nid='remote'\nquery='nature'\n"

func TestMixedPlaybackRecoversFailedDiscoveryOnDemand(t *testing.T) {
	for _, action := range []string{"next", "scheduled"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				backend := &fakeWallpaperBackend{}
				s, root := testService(t, backend)
				defer s.Close()
				s.interval = 10 * time.Second
				if err := os.WriteFile(s.request.ConfigPath, []byte(localTOML(root)+remoteSearchFixture), 0600); err != nil {
					t.Fatal(err)
				}
				var listings atomic.Int32
				s.request.Providers = map[string]source.Provider{"wallhaven": metadataProvider{changedProvider{listing: func(context.Context, source.DiscoverParams) (source.Page, error) {
					if listings.Add(1) == 1 {
						return source.Page{}, source.Failure("unavailable", "offline fixture")
					}
					return source.Page{Candidates: []source.Candidate{metadataCandidate("recovered")}, NextCursor: json.RawMessage("null")}, nil
				}}}}
				s.StartDiscovery()
				synctest.Wait()
				if _, err := s.Action(t.Context(), "next"); err != nil {
					t.Fatal(err)
				}
				time.Sleep(35 * time.Second)
				synctest.Wait()
				if listings.Load() != 1 || backend.calls != 1 {
					t.Fatalf("paused retry or interrupted local playback: listings=%d applies=%d", listings.Load(), backend.calls)
				}
				if action == "scheduled" {
					if _, err := s.Action(t.Context(), "resume"); err != nil {
						t.Fatal(err)
					}
					go s.Run(nil)
					time.Sleep(s.interval + time.Second)
				} else if _, err := s.Action(t.Context(), "next"); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if listings.Load() != 2 || backend.calls != 2 || s.Status().Providers[1].Inputs[0].State != "ready" {
					t.Fatalf("recovery after %s: listings=%d applies=%d health=%+v", action, listings.Load(), backend.calls, s.Status().Providers)
				}
			})
		})
	}
}

func TestListedUnplayableSourceRefillsOnNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := testService(t, &fakeWallpaperBackend{})
		defer s.Close()
		s.interval = 10 * time.Second
		if err := os.WriteFile(s.request.ConfigPath, []byte("version=1\n"+remoteSearchFixture), 0600); err != nil {
			t.Fatal(err)
		}
		var listings, resolves atomic.Int32
		listing := metadataProvider{changedProvider{listing: func(context.Context, source.DiscoverParams) (source.Page, error) {
			id := fmt.Sprintf("listing-%d", listings.Add(1))
			return source.Page{Candidates: []source.Candidate{metadataCandidate(id)}, NextCursor: json.RawMessage("null")}, nil
		}}}
		s.request.Providers = map[string]source.Provider{"wallhaven": retryResolveProvider{Provider: listing, calls: &resolves, failure: source.Failure("not_found", "gone")}}
		s.StartDiscovery()
		synctest.Wait()
		time.Sleep(s.interval)
		if _, err := s.Action(t.Context(), "next"); err == nil {
			t.Fatal("unplayable original was applied")
		}
		synctest.Wait()
		if listings.Load() != 2 || resolves.Load() != 1 || s.Status().HistoryLength != 0 {
			t.Fatalf("unplayable inventory: listings=%d resolves=%d status=%+v", listings.Load(), resolves.Load(), s.Status())
		}
	})
}

func TestIdleDiscoveryProjectsAndReclaimsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := testService(t, &fakeWallpaperBackend{})
		defer s.Close()
		var settings discoverySettings
		var maintenance catalogMaintenance
		var projections, sweeps int
		for range 30 {
			if settings.reload(s.request.ConfigPath) {
				projections++
			}
			if maintenance.tick(s, settings) {
				sweeps++
			}
			time.Sleep(time.Second)
		}
		if !settings.valid || projections != 1 || sweeps != 1 {
			t.Fatalf("30 paused ticks: valid=%t projections=%d sweep transactions=%d", settings.valid, projections, sweeps)
		}
		t.Logf("30 paused ticks: %d input projection, %d reclamation transaction", projections, sweeps)
		time.Sleep(time.Hour)
		if !maintenance.tick(s, settings) {
			t.Fatal("completed sweep never restarted")
		}

	})
}

func TestMixedPlaybackRecoversEmptyAndFilteredInputsFairly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, root := testService(t, &fakeWallpaperBackend{})
		defer s.Close()
		s.interval = 10 * time.Second
		body := localTOML(root) + remoteSearchFixture + "[providers.searches.image_rules]\nmin_width=10000\nmin_height=1\nratio='any'\n[[providers.searches]]\nid='zero'\nquery='zero'\n"
		if err := os.WriteFile(s.request.ConfigPath, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		var filtered, empty atomic.Int32
		s.request.Providers = map[string]source.Provider{"wallhaven": metadataProvider{changedProvider{listing: func(_ context.Context, params source.DiscoverParams) (source.Page, error) {
			var settings source.WallhavenConfig
			if err := json.Unmarshal(params.Config, &settings); err != nil {
				return source.Page{}, err
			}
			candidates := []source.Candidate{}
			if settings.Query == "zero" {
				empty.Add(1)
			} else {
				filtered.Add(1)
				candidates = append(candidates, metadataCandidate("too-small"))
			}
			return source.Page{Candidates: candidates, NextCursor: json.RawMessage("null")}, nil
		}}}}
		s.StartDiscovery()
		synctest.Wait()
		time.Sleep(s.interval)
		synctest.Wait()
		if empty.Load() != 1 || filtered.Load() != 1 {
			t.Fatal("paused sources polled after startup")
		}
		for i := 0; i < 2; i++ {
			if _, err := s.Action(t.Context(), "next"); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if sum := empty.Load() + filtered.Load(); sum != int32(3+i) {
				t.Fatalf("wanted one sibling opportunity on action %d, got %d total", i+1, sum)
			}
		}
		if empty.Load() != 2 || filtered.Load() != 2 {
			t.Fatalf("starved inputs: empty=%d dimension mismatch=%d", empty.Load(), filtered.Load())
		}
	})
}

func TestDiscoveryCancelsInvalidatedListingAndResumesAfterEdit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := testService(t, &fakeWallpaperBackend{})
		defer s.Close()
		var calls, canceled atomic.Int32
		s.request.Source = changedProvider{listing: func(ctx context.Context, p source.DiscoverParams) (source.Page, error) {
			if calls.Add(1) == 1 {
				<-ctx.Done()
				canceled.Add(1)
				return source.Page{}, ctx.Err()
			}
			return (local.Provider{}).Discover(ctx, p)
		}}
		s.StartDiscovery()
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatal("startup listing did not begin")
		}
		if err := os.WriteFile(s.request.ConfigPath, []byte("invalid TOML"), 0600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		status := s.Status()
		if canceled.Load() != 1 || status.Refreshing || len(status.RefreshWarnings) == 0 {
			t.Fatalf("invalid edit retained worker: %+v", status)
		}
		newRoot := t.TempDir()
		if err := os.WriteFile(s.request.ConfigPath, []byte(localTOML(newRoot)), 0600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		status = s.Status()
		if calls.Load() != 2 || status.Refreshing || len(status.Providers) != 1 || status.Providers[0].State != "empty" {
			t.Fatalf("valid edit did not list new root: %+v", status)
		}
		if retries, err := s.store.LoadRetries(t.Context()); err != nil || len(retries) != 0 {
			t.Fatalf("superseded listing persisted failure: %+v %v", retries, err)
		}
	})
}

func TestLocalFallbackRequestsRecoveryAfterOneOfSeveralBadOriginals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := &fakeWallpaperBackend{}
		s, root := testService(t, backend)
		defer s.Close()
		s.interval = 10 * time.Second
		if err := os.WriteFile(s.request.ConfigPath, []byte(localTOML(root)+remoteSearchFixture), 0600); err != nil {
			t.Fatal(err)
		}
		var listings, resolves atomic.Int32
		listing := metadataProvider{changedProvider{listing: func(context.Context, source.DiscoverParams) (source.Page, error) {
			listings.Add(1)
			return source.Page{Candidates: []source.Candidate{metadataCandidate("gone-1"), metadataCandidate("gone-2")}, NextCursor: json.RawMessage("null")}, nil
		}}}
		s.request.Providers = map[string]source.Provider{"wallhaven": retryResolveProvider{Provider: listing, calls: &resolves, failure: source.Failure("not_found", "fixture original gone")}}
		s.draw = func(n int) int { return n - 1 } // Remote first, then local in the balanced round.
		s.StartDiscovery()
		synctest.Wait()
		time.Sleep(s.interval)
		if _, err := s.Action(t.Context(), "next"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if listings.Load() != 2 || resolves.Load() != 1 || backend.calls != 1 || s.Status().Current.SourceID != "home" {
			t.Fatalf("no recovery across fallback: listings=%d resolves=%d applies=%d", listings.Load(), resolves.Load(), backend.calls)
		}
	})
}

func TestActiveDiscoveryRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		failures   int32
		delays     []int
	}{
		{"recover", "unavailable", 2, []int{5, 10}},
		{"quota", "rate_limited", 1, []int{45}},
		{"pause", "unavailable", 1, nil},
		{"exhaust", "timeout", 6, []int{5, 10, 20, 40, 80}},
		{"credentials", "auth_rejected", 1, nil},
		{"settings", "invalid_config", 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				backend := &fakeWallpaperBackend{}
				s, root := testService(t, backend)
				defer s.Close()
				if err := os.WriteFile(s.request.ConfigPath, []byte(localTOML(root)+remoteSearchFixture), 0600); err != nil {
					t.Fatal(err)
				}
				var calls atomic.Int32
				s.request.Providers = map[string]source.Provider{"wallhaven": metadataProvider{changedProvider{listing: func(context.Context, source.DiscoverParams) (source.Page, error) {
					if calls.Add(1) <= tc.failures {
						if tc.code == "rate_limited" {
							hint := int64(45)
							return source.Page{}, &source.Error{Code: tc.code, RetryAfterSeconds: &hint}
						}
						if tc.code == "timeout" {
							return source.Page{}, context.DeadlineExceeded
						}
						return source.Page{}, source.Failure(tc.code, "fixture")
					}
					return source.Page{Candidates: []source.Candidate{metadataCandidate("recovered")}, NextCursor: json.RawMessage("null")}, nil
				}}}}
				if _, err := s.Action(t.Context(), "resume"); err != nil {
					t.Fatal(err)
				}
				s.StartDiscovery()
				synctest.Wait()
				if tc.name == "pause" {
					if _, err := s.Action(t.Context(), "pause"); err != nil {
						t.Fatal(err)
					}
					time.Sleep(time.Minute)
					synctest.Wait()
					if calls.Load() != 1 {
						t.Fatal("retried while paused")
					}
					if _, err := s.Action(t.Context(), "resume"); err != nil {
						t.Fatal(err)
					}
					time.Sleep(time.Second)
					synctest.Wait()
					if calls.Load() != 2 || len(s.Status().RefreshWarnings) != 0 {
						t.Fatal("did not recover after resume")
					}
					return
				}
				for i, delay := range tc.delays {
					time.Sleep(time.Duration(delay)*time.Second - time.Millisecond)
					synctest.Wait()
					status := s.Status()
					if calls.Load() != int32(i+1) || len(status.RefreshWarnings) != 0 || status.Providers[1].Inputs[0].Failure == nil {
						t.Fatalf("before retry %d: calls=%d health=%+v warnings=%v", i+1, calls.Load(), status.Providers, status.RefreshWarnings)
					}
					time.Sleep(time.Millisecond)
					synctest.Wait()
				}
				time.Sleep(10 * time.Minute)
				synctest.Wait()
				status := s.Status()
				if calls.Load() != int32(len(tc.delays)+1) || backend.calls != 0 || (len(status.RefreshWarnings) > 0) != (tc.failures >= calls.Load()) {
					t.Fatalf("calls=%d applies=%d warnings=%v", calls.Load(), backend.calls, status.RefreshWarnings)
				}
				if tc.name == "exhaust" {
					if _, err := s.Action(t.Context(), "next"); err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
					status = s.Status()
					if calls.Load() != 7 || len(status.RefreshWarnings) != 0 {
						t.Fatalf("demand recovery: calls=%d warnings=%v", calls.Load(), status.RefreshWarnings)
					}
				}
				if tc.failures < calls.Load() && status.Providers[1].State != "ready" {
					t.Fatalf("failed to recover: %+v", status.Providers)
				}
			})
		})
	}
}

func TestSharedLimitRecoveryBeyondWorkerCapacity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := testService(t, &fakeWallpaperBackend{})
		defer s.Close()
		body := "version=1\n" + remoteSearchFixture
		for i := range maxDiscoveryWorkers {
			body += fmt.Sprintf("[[providers.searches]]\nid='extra-%d'\nquery='nature'\n", i)
		}
		if err := os.WriteFile(s.request.ConfigPath, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		s.request.Providers = map[string]source.Provider{"wallhaven": metadataProvider{changedProvider{listing: func(context.Context, source.DiscoverParams) (source.Page, error) {
			return source.Page{Candidates: []source.Candidate{}, NextCursor: json.RawMessage("null")}, nil
		}}}}
		s.observeRetry(catalog.RetryKey{ProviderID: "wallhaven", InputID: "other", Revision: "prior", Scope: "discovery"}, "discovery", &source.Error{Code: "rate_limited"})
		if _, err := s.Action(t.Context(), "resume"); err != nil {
			t.Fatal(err)
		}
		s.StartDiscovery()
		synctest.Wait()
		time.Sleep(6 * time.Second)
		synctest.Wait()
		status := s.Status()
		if len(status.Providers) != 1 || status.Providers[0].State != "empty" || len(status.RefreshWarnings) != 0 {
			t.Fatalf("queued searches lost after first success: %+v", status.RefreshWarnings)
		}
	})
}
