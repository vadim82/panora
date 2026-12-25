package playback

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vadim82/panora/internal/source"
)

const maxProviderCountPages = 100

type ProviderCountRequest struct {
	ProviderID string            `json:"provider_id"`
	Revision   string            `json:"revision"`
	Settings   json.RawMessage   `json:"settings"`
	Rules      *SourceImageRules `json:"image_rules,omitempty"`
}

type ProviderCount struct {
	SampleToken string `json:"sample_token,omitempty"`
	Count       int    `json:"count"`
	Unknown     int    `json:"unknown"`
	Complete    bool   `json:"complete"`
}

// CountProviderMatches explicitly queries draft metadata. Unlike playback
// discovery, it never commits candidates or opens original files.
func (s *Service) CountProviderMatches(ctx context.Context, req ProviderCountRequest) (ProviderCount, error) {
	return s.countProviderMatches(ctx, req, 10*time.Second)
}

func (s *Service) countProviderMatches(ctx context.Context, req ProviderCountRequest, budget time.Duration) (ProviderCount, error) {
	if !source.ValidExternalID(req.ProviderID) {
		return ProviderCount{}, &Error{Code: "invalid_request", Message: "choose an installed provider"}
	}
	operation, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	ctx, finishCount := context.WithTimeout(operation, budget)
	defer finishCount()
	rules, ratio, err := s.draftSearchRules(ctx, req.Revision, req.Rules)
	if err != nil {
		return ProviderCount{}, err
	}
	input := ExternalInputConfig{Values: string(req.Settings), ImageRules: req.Rules}
	if err := s.validateProviderSettings(ctx, req.ProviderID, input); err != nil {
		return ProviderCount{}, err
	}
	provider := s.request.provider(req.ProviderID)
	unavailable := &Error{Code: "unavailable", Message: "the provider could not finish counting matches"}
	description, err := provider.Describe(ctx)
	if err != nil {
		return ProviderCount{}, unavailable
	}
	query := source.DiscoverParams{
		Config: req.Settings, Cursor: json.RawMessage("null"), Limit: source.MaxPageSize,
		Filter: discoveryFilter(rules, ratio, description.FilterHints),
	}
	seen := make(map[string]bool)
	cursors := make(map[string]bool)
	var result ProviderCount
	thumbnailer, ok := provider.(source.Thumbnailer)
	wantSamples := ok && slices.Contains(description.Operations, "thumbnails")
	var samples []draftSample
	for pageIndex := range maxProviderCountPages {
		page, err := provider.Discover(ctx, query)
		// Keep completed pages on our own scan deadline only. The caller
		// may have canceled the whole operation or superseded this draft.
		if pageIndex > 0 && ctx.Err() == context.DeadlineExceeded && operation.Err() == nil {
			break
		}
		if err != nil || ctx.Err() != nil || len(page.Candidates) > query.Limit || len(page.NextCursor) > source.MaxCursorBytes || !json.Valid(page.NextCursor) {
			return ProviderCount{}, unavailable
		}
		for _, candidate := range page.Candidates {
			if seen[candidate.ID] {
				continue
			}
			seen[candidate.ID] = true
			d := candidate.Dimensions
			if d == nil {
				result.Unknown++
			} else if rules.matches(ImageInfo{Width: d.Width, Height: d.Height}, ratio) {
				result.Count++
				if wantSamples && len(samples) < source.MaxThumbnails {
					samples = append(samples, newDraftSample(candidate))
				}
			}
		}
		if source.IsNull(page.NextCursor) {
			result.Complete = true
			break
		}
		if cursors[string(page.NextCursor)] {
			break
		}
		cursors[string(page.NextCursor)] = true
		query.Cursor = page.NextCursor
	}
	if len(samples) > 0 && operation.Err() == nil {
		result.SampleToken = s.draftSamples.offer(thumbnailer, samples)
	}
	return result, nil
}

// A count authorizes one short-lived preview batch. Keep only the minimum
// metadata needed for display, never a client-supplied list of arbitrary IDs.
type draftSample struct {
	id     string
	sample source.SearchSample
}

func newDraftSample(c source.Candidate) draftSample {
	sample := source.SearchSample{Width: c.Dimensions.Width, Height: c.Dimensions.Height}
	if c.Attribution != nil {
		title := strings.TrimSpace(c.Attribution.Title)
		sample.Title = strings.ToValidUTF8(title[:min(len(title), 256)], "")
	}
	return draftSample{id: c.ID, sample: sample}
}

type draftBatch struct {
	token    string
	expires  time.Time
	provider source.Thumbnailer
	items    []draftSample
}

type draftSampleQueue struct {
	mu      sync.Mutex
	batches [8]draftBatch
	next    int
	worker  sync.Mutex
}

func (q *draftSampleQueue) offer(provider source.Thumbnailer, items []draftSample) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	token := rand.Text()
	q.batches[q.next] = draftBatch{token: token, expires: time.Now().Add(15 * time.Second), provider: provider, items: items}
	q.next = (q.next + 1) % len(q.batches)
	return token
}

func (q *draftSampleQueue) take(token string) draftBatch {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, b := range q.batches {
		if token != "" && b.token == token {
			q.batches[i] = draftBatch{}
			return b
		}
	}
	return draftBatch{}
}

// ProviderSamples is optional. Drop overlapping batches rather than queue
// obsolete work or claim both provider subprocess slots for thumbnails.
func (s *Service) ProviderSamples(ctx context.Context, token string) []source.SearchSample {
	q := &s.draftSamples
	b := q.take(token)
	if !time.Now().Before(b.expires) || ctx.Err() != nil || s.ctx.Err() != nil || !q.worker.TryLock() {
		return nil
	}
	defer q.worker.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	ids := make([]string, len(b.items))
	for i, c := range b.items {
		ids[i] = c.id
	}
	images, err := b.provider.Thumbnails(ctx, ids)
	if err != nil || ctx.Err() != nil || len(images) != len(b.items) {
		return nil
	}
	var samples []source.SearchSample
	for i, image := range images {
		if image != "" {
			sample := b.items[i].sample
			sample.Thumbnail = image
			samples = append(samples, sample)
		}
	}
	return samples
}
