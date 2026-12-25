package playback

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vadim82/panora/internal/catalog"
	"github.com/vadim82/panora/internal/source"
)

const (
	maxDiscoveryWorkers     = 4
	discoveryDemandCapacity = 10
	discoveryLowWaterMark   = 10
)

// StartDiscovery starts one owned coordinator. Close cancels and joins its jobs.
func (s *Service) StartDiscovery() {
	s.discoveryMu.Lock()
	defer s.discoveryMu.Unlock()
	if s.discoveryStarted || s.ctx.Err() != nil {
		return
	}
	s.discoveryStarted = true
	s.statusMu.Lock()
	s.status.Refreshing = true
	s.statusMu.Unlock()
	go s.runDiscovery()
}

type discoverySchedule struct {
	catalogRevision string
	provider        ProviderConfig
	input           providerInput
	next            time.Time
	cancel          context.CancelFunc
	health          InputRefreshHealth
	used            int
	retryAt         time.Time
	recovering      bool
}

func (job *discoverySchedule) deadline() time.Time {
	if job.recovering {
		return job.retryAt
	}
	return job.next
}

func transientDiscovery(code string) bool {
	switch code {
	case "unavailable", "timeout", "discovery_failed", "rate_limited":
		return true
	}
	return false
}

// The persisted input counter bounds background retries across restarts.
// A provider-wide delay can postpone a retry without resetting that budget.
func (s *Service) canRecoverDiscovery(key catalog.RetryKey, gate catalog.RetryState) bool {
	if !transientDiscovery(gate.Code) {
		return false
	}
	input := gate
	if gate.Scope != "discovery" {
		input = s.retryGate(key, "")
	}
	return input.Attempts <= 5 && (input.Attempts == 0 || transientDiscovery(input.Code))
}

type discoveryResult struct {
	catalogRevision string
	key             string
	job             *discoverySchedule
	err             error
	counts          RefreshCounts
}

func discoveryKey(provider, input string) string { return provider + "/" + input }

type discoveryDemand struct {
	accepted  catalog.Identity
	interval  time.Duration
	remaining int
}

// Keep the selected input supplied and offer at most one other depleted input
// a recovery attempt. The least recently attempted job gets the next turn.
func (s *Service) scheduleDemand(jobs map[string]*discoverySchedule, demand discoveryDemand, now time.Time) {
	var recovery *discoverySchedule
	var oldest time.Time
	var recoveryKey string
	acceptedKey := discoveryKey(demand.accepted.ProviderID, demand.accepted.InputID)
	for key, job := range jobs {
		failed := job.health.State == "failed"
		selected := acceptedKey == key && job.input.revision == demand.accepted.Revision
		if selected {
			job.used++
			if !failed && job.provider.ID != "local" && demand.remaining-job.used >= discoveryLowWaterMark {
				continue
			}
		} else if !failed && job.health.State != "empty" {
			if depleted, _ := s.depletedInputs.Load(key); depleted != job.input.revision {
				continue
			}
		}
		if job.cancel != nil || !job.next.IsZero() {
			continue
		}
		if !failed && job.health.LastSuccess != nil && now.Before(job.health.LastSuccess.Add(demand.interval)) {
			continue
		}
		if source.ValidInputProviderID(job.provider.ID) && !s.request.inputProviderAvailable(job.provider.ID) {
			continue
		}
		retryKey := catalog.RetryKey{ProviderID: job.provider.ID, InputID: job.input.id, Revision: job.input.revision, Scope: "discovery"}
		if now.Before(s.retryUntil(retryKey, "provider_metadata")) {
			continue
		}
		if selected {
			job.next = now
			continue
		}
		var lastAttempt time.Time
		if job.health.LastAttempt != nil {
			lastAttempt = *job.health.LastAttempt
		}
		if recovery == nil || lastAttempt.Before(oldest) || lastAttempt.Equal(oldest) && key < recoveryKey {
			recovery, oldest, recoveryKey = job, lastAttempt, key
		}
	}
	if recovery != nil {
		recovery.next = now
	}
}

type discoveryProvider struct {
	ProviderConfig
	inputs []providerInput
}

func projectDiscovery(config Config) []discoveryProvider {
	providers := make([]discoveryProvider, 0, len(config.Providers))
	for _, p := range config.Providers {
		providers = append(providers, discoveryProvider{p, providerInputs(p, config.Filters.MaxDepth, sourceDefaultRules(config))})
	}
	return providers
}

// Retain the last good projection for health diagnostics during invalid edits.
// Workers and catalog maintenance only use a valid current revision.
type discoverySettings struct {
	revision      string
	loaded, valid bool
	config        Config
	providers     []discoveryProvider
}

func (d *discoverySettings) reload(path string) bool {
	data, err := readConfigBytes(path)
	revision := ""
	if err == nil {
		revision = configRevision(data)
	}
	if d.loaded && d.revision == revision {
		return false
	}
	d.loaded, d.revision, d.valid = true, revision, false
	if err == nil {
		if config, _, err := ParseConfig(data); err == nil {
			d.valid, d.config, d.providers = true, config, projectDiscovery(config)
		}
	}
	return true
}

func reconcileDiscovery(jobs map[string]*discoverySchedule, providers []discoveryProvider, now time.Time) {
	wanted := map[string]bool{}
	for _, p := range providers {
		if !p.Enabled {
			continue
		}
		for _, input := range p.inputs {
			if input.disabled {
				continue
			}
			key := discoveryKey(p.ID, input.id)
			wanted[key] = true
			old := jobs[key]
			if old != nil && old.input.revision == input.revision {
				continue
			}
			if old != nil && old.cancel != nil {
				old.cancel()
			}
			jobs[key] = &discoverySchedule{provider: p.ProviderConfig, input: input, next: now, health: InputRefreshHealth{ID: input.id, Revision: input.revision, State: "pending"}}
		}
	}
	for key, job := range jobs {
		if !wanted[key] {
			if job.cancel != nil {
				job.cancel()
			}
			delete(jobs, key)
		}
	}
}

func (s *Service) runDiscovery() {
	defer close(s.discoveryDone)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	jobs := map[string]*discoverySchedule{}
	completed := make(chan discoveryResult, maxDiscoveryWorkers)
	// Active keys also include canceled obsolete jobs until they have joined.
	active := map[string]*discoverySchedule{}
	var settings discoverySettings
	var configWarning string
	var maintenance catalogMaintenance
	finish := func(result discoveryResult) {
		delete(active, result.key)
		result.job.cancel()
		result.job.cancel = nil
		if jobs[result.key] != result.job || s.ctx.Err() != nil {
			return
		}
		job := result.job
		s.observeRetry(catalog.RetryKey{ProviderID: job.provider.ID, InputID: job.input.id, Revision: job.input.revision, Scope: "discovery"}, "discovery", result.err)
		job.health.Counts = &result.counts
		job.health.Failure = refreshFailure(result.err)
		if result.err != nil {
			job.health.State = "failed"
		} else {
			job.catalogRevision = result.catalogRevision
			job.used = 0
			s.depletedInputs.CompareAndDelete(result.key, job.input.revision)
			now := time.Now().UTC()
			job.health.LastSuccess = &now
			job.health.State = "ready"
			if result.counts.Inspected == 0 {
				job.health.State = "empty"
			}
		}
		s.notify()
	}
	for {
		first := !settings.loaded
		if settings.reload(s.request.ConfigPath) {
			s.observeConfigurationRevision(settings.revision, !settings.valid)
			s.wakeLookahead()
			maintenance = catalogMaintenance{}
			s.depletedInputs.Clear()
			if settings.valid {
				configWarning = ""
				config := settings.config
				s.theme.settings.Store(&config)
				reconcileDiscovery(jobs, settings.providers, time.Now())
				s.observeSourceConfig(settings.config)
			} else {
				s.theme.settings.Store(nil)
				configWarning = "discovery configuration invalid; check config.toml"
				reconcileDiscovery(jobs, nil, time.Now())
			}
			if first {
				go s.runThemeDiscovery()
			}
		}
		if settings.valid {
			localActive, remoteActive := 0, 0
			for _, job := range active {
				if job.provider.ID == "local" {
					localActive++
				} else {
					remoteActive++
				}
			}
			s.statusMu.RLock()
			paused := s.status.Paused
			s.statusMu.RUnlock()
			keys := make([]string, 0, len(jobs))
			now := time.Now()
			for key, job := range jobs {
				retryKey := catalog.RetryKey{ProviderID: job.provider.ID, InputID: job.input.id, Revision: job.input.revision, Scope: "discovery"}
				gate := s.retryGate(retryKey, "provider_metadata")
				if job.provider.ID == source.UltrawideID && active[key] == nil && job.next.IsZero() && !now.Before(gate.NextAt) {
					if provider, ok := s.request.provider(source.UltrawideID).(source.UltrawideEditor); ok {
						state := provider.Status()
						changed := state.Revision != "" && job.catalogRevision != state.Revision
						due := job.health.State != "failed" && !paused && state.Checked+86400 <= now.Unix() && state.Retry <= now.Unix()
						if changed || due {
							job.next = now
						}
					}
				}
				if job.provider.ID == source.AlphaCodersID && gate.NextAt.IsZero() && job.health.Failure != nil &&
					(job.health.Failure.Code == "auth_required" || job.health.Failure.Code == "auth_rejected") &&
					s.request.inputProviderAvailable(job.provider.ID) {
					job.next = now
				}
				if !job.next.IsZero() && time.Now().Before(gate.NextAt) {
					// An already-closed gate consumes this request. Expiry alone
					// must not dispatch a worker while playback is paused.
					job.next, job.health.State = time.Time{}, "failed"
					job.health.Failure = failureForCode(gate.Stage, gate.Code)
				}
				// Keep automatic recovery separate from explicit demand so a pause
				// during backoff stops retries without blocking manual Next.
				// Keep the due time for queued searches even if a sibling
				// succeeds and clears their shared provider limit first.
				if job.health.State != "failed" {
					job.retryAt = time.Time{}
				} else if !gate.NextAt.IsZero() {
					if s.canRecoverDiscovery(retryKey, gate) {
						job.retryAt = gate.NextAt
					} else {
						job.retryAt = time.Time{}
					}
				}
				job.recovering = !paused && !job.retryAt.IsZero()
				due := job.deadline()
				if !due.IsZero() && active[key] == nil && !now.Before(due) {
					keys = append(keys, key)
				}
			}
			slices.SortFunc(keys, func(a, b string) int {
				if order := jobs[a].deadline().Compare(jobs[b].deadline()); order != 0 {
					return order
				}
				return strings.Compare(a, b)
			})
			for _, key := range keys {
				job := jobs[key]
				local := job.provider.ID == "local"
				if local && localActive >= 1 || !local && remoteActive >= maxDiscoveryWorkers-1 {
					continue
				}
				job.retryAt = time.Time{}
				job.recovering = false
				lifetime := 3 * time.Second
				if job.provider.ID == source.UltrawideID {
					lifetime += 12 * time.Second
				}
				ctx, cancel := context.WithTimeout(s.ctx, lifetime)
				job.cancel = cancel
				job.next = time.Time{}
				now := time.Now().UTC()
				job.health.LastAttempt = &now
				job.health.Counts = nil
				job.health.State = "refreshing"
				job.health.Failure = nil
				active[key] = job
				if local {
					localActive++
				} else {
					remoteActive++
				}
				budget := max(1, maxDiscoveryPages/len(jobs))
				p, input := job.provider, job.input
				go func() {
					result := discoveryResult{key: key, job: job}
					if p.ID == source.UltrawideID {
						if provider, ok := s.request.provider(p.ID).(source.UltrawideEditor); ok {
							err := provider.Refresh(ctx, false)
							state := provider.Status()
							if err != nil && state.Revision == "" {
								result.err = err
								completed <- result
								return
							}
							result.catalogRevision = state.Revision
						}
					}
					scanCtx, stop := context.WithTimeout(ctx, 3*time.Second)
					defer stop()
					result.counts, result.err = s.refreshInputCounts(scanCtx, p, input, budget)
					completed <- result
				}()
			}
		}
		s.publishDiscoveryHealth(settings.providers, jobs, len(active) > 0, configWarning)
		select {
		case <-s.ctx.Done():
			for _, job := range active {
				job.cancel()
			}
			for len(active) > 0 {
				finish(<-completed)
			}
			s.publishDiscoveryHealth(settings.providers, jobs, false, configWarning)
			return
		case result := <-completed:
			finish(result)
		case <-ticker.C:
			if settings.valid {
				maintenance.tick(s, settings)
			}
		case demand := <-s.discoveryDemand:
			s.scheduleDemand(jobs, demand, time.Now())
		case <-s.discoveryWake:
		}
	}
}

func (s *Service) refreshInputCounts(ctx context.Context, p ProviderConfig, input providerInput, budget int) (RefreshCounts, error) {
	counts := RefreshCounts{Scope: "committed_metadata_in_attempt"}
	provider := s.request.provider(p.ID)
	if provider == nil {
		return counts, fmt.Errorf("provider unavailable")
	}
	key := catalog.RetryKey{ProviderID: p.ID, InputID: input.id, Revision: input.revision, Scope: "discovery"}
	provider = retryProvider{Provider: provider, before: func() error { return s.checkRetry(key, "provider_metadata") }}
	if input.rules != nil {
		provider = &discoveryHintsProvider{
			Provider: provider,
			rules:    *input.rules,
			resolveRatio: func(ctx context.Context, rule *RatioRule) *RatioRule {
				s.statusMu.RLock()
				backend := s.effectiveSettings.Backend
				s.statusMu.RUnlock()
				resolved, _ := s.resolveRatioRule(ctx, rule, backend)
				return resolved
			},
		}
	}

	commit := func(ctx context.Context, scan catalog.Scan, scope string, page source.Page) error {
		err := s.commitDiscoveryPage(ctx, scan, scope, page)
		if err == nil {
			counts.Pages++
			counts.Inspected += len(page.Candidates)
		}
		return err
	}
	err := discoverMetadataWithCommit(ctx, s.store, provider, p.ID, input.id, input.revision, input.scope, input.config, commit, budget)
	return counts, err
}

// Re-read current settings immediately before each page transaction. An old job
// cannot enroll candidates once it observes a disabled, removed or revised input.
// Selection independently checks its own current configuration revision.
func (s *Service) commitDiscoveryPage(ctx context.Context, scan catalog.Scan, scope string, page source.Page) error {
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	config, _, err := LoadConfig(s.request.ConfigPath)
	if err != nil {
		return fmt.Errorf("check discovery configuration: %w", err)
	}
	for _, p := range config.Providers {
		if p.ID == scan.ProviderID && p.Enabled && config.InputRevision(p.ID, scan.InputID) == scan.Revision {
			if _, enabled := p.enabledInputRules(scan.InputID); enabled {
				_, err := s.store.CommitPage(ctx, scan, scope, page)
				return err
			}
		}
	}
	return catalog.ErrStaleScan
}
