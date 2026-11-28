package playback

import (
	"context"
	"time"

	"github.com/vadim82/panora/internal/catalog"
)

const retiredCatalogGrace = 24 * time.Hour
const reclaimPlaybackLead = 100 * time.Millisecond

// Finish bounded batches on consecutive ticks. After a full pass, allow
// time for more entries to age out of the retirement grace period.
type catalogMaintenance struct {
	cursor catalog.ReclaimCursor
	next   time.Time
}

func (m *catalogMaintenance) tick(s *Service, settings discoverySettings) bool {
	if time.Now().Before(m.next) {
		return false
	}
	next, ok := s.reclaimCatalog(m.cursor, settings)
	if ok {
		m.cursor = next
		if next == (catalog.ReclaimCursor{}) {
			m.next = time.Now().Add(time.Hour)
		}
	}
	return ok
}

// Reclaim only between actions so an uncommitted selection cannot lose its
// membership. Never queue playback behind a long scan or a configuration writer.
func (s *Service) reclaimCatalog(cursor catalog.ReclaimCursor, settings discoverySettings) (catalog.ReclaimCursor, bool) {
	s.statusMu.RLock()
	setupRequired, scheduled := s.status.SetupRequired, s.status.NextAt
	s.statusMu.RUnlock()
	if !setupRequired && scheduled != nil && time.Until(*scheduled) <= reclaimPlaybackLead {
		return cursor, false
	}
	if !s.configMu.TryRLock() {
		return cursor, false
	}
	defer s.configMu.RUnlock()
	saved, err := readConfigBytes(s.request.ConfigPath)
	if err != nil || configRevision(saved) != settings.revision {
		return cursor, false
	}
	var inputs []catalog.InputRevision
	for _, p := range settings.providers {
		for _, input := range p.inputs {
			inputs = append(inputs, catalog.InputRevision{ProviderID: p.ID, InputID: input.id, Revision: input.revision})
		}
	}
	if theme := settings.config.OmarchyTheme; theme != nil {
		input := catalog.InputRevision{ProviderID: omarchyProvider, InputID: theme.ID}
		if observed := s.theme.observation.Load(); observed != nil {
			input.Revision = observed.active.ID
		}
		inputs = append(inputs, input)
		if collection := s.theme.collection.Load(); collection != nil && collection.sourceID == theme.ID && collection.active.ID != input.Revision {
			inputs = append(inputs, catalog.InputRevision{ProviderID: omarchyProvider, InputID: theme.ID, Revision: collection.active.ID})
		}
	}
	if !s.actionMu.TryLock() {
		return cursor, false
	}
	defer s.actionMu.Unlock()
	if !s.state.Paused && !setupRequired && !s.nextAt.IsZero() && time.Until(s.nextAt) <= reclaimPlaybackLead {
		return cursor, false
	}
	if !s.retryMu.TryLock() {
		return cursor, false
	}
	defer s.retryMu.Unlock()
	ctx, cancel := context.WithTimeout(s.ctx, 75*time.Millisecond)
	defer cancel()
	next, retired, err := s.store.ReclaimObsolete(ctx, inputs, time.Now().Add(-retiredCatalogGrace), cursor)
	if err != nil {
		return cursor, false
	}
	for _, key := range retired {
		delete(s.retries, key)
	}
	return next, true
}
