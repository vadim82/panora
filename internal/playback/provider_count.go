package playback

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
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
	Samples  []source.SearchSample `json:"samples,omitempty"`
	Count    int                   `json:"count"`
	Unknown  int                   `json:"unknown"`
	Complete bool                  `json:"complete"`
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
	operation, cancel := context.WithTimeout(ctx, budget+4*time.Second)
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
	var samples []source.Candidate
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
					samples = append(samples, candidate)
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
		result.Samples = providerSamples(operation, thumbnailer, samples)
	}
	return result, nil
}

// Thumbnail failures leave the metadata count intact. Empty entries preserve
// the positions of later successes in the provider's batch response.
func providerSamples(ctx context.Context, provider source.Thumbnailer, candidates []source.Candidate) []source.SearchSample {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	ids := make([]string, len(candidates))
	for i, c := range candidates {
		ids[i] = c.ID
	}
	images, err := provider.Thumbnails(ctx, ids)
	if err != nil || len(images) != len(candidates) {
		return nil
	}
	var samples []source.SearchSample
	for i, image := range images {
		if image == "" {
			continue
		}
		c := candidates[i]
		sample := source.SearchSample{Width: c.Dimensions.Width, Height: c.Dimensions.Height, Thumbnail: image}
		if c.Attribution != nil {
			title := strings.TrimSpace(c.Attribution.Title)
			sample.Title = strings.ToValidUTF8(title[:min(len(title), 256)], "")
		}
		samples = append(samples, sample)
	}
	return samples
}
