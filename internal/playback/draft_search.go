package playback

import (
	"context"
	"errors"

	"github.com/vadim82/panora/internal/source"
)

func (s *Service) draftSearchRules(ctx context.Context, revision string, draft *SourceImageRules) (SourceImageRules, *RatioRule, error) {
	config, _, saved, readErr := ReadConfig(s.request.ConfigPath)
	if readErr != nil {
		return SourceImageRules{}, nil, invalidSavedConfiguration()
	}
	if revision == "" || configRevision(saved) != revision {
		return SourceImageRules{}, nil, &Error{Code: "config_conflict", Message: "settings changed; reload them before checking this draft"}
	}
	if err := validateSourceRules(draft); err != nil {
		return SourceImageRules{}, nil, &Error{Code: "invalid_settings", Message: err.Error()}
	}
	rules := effectiveSourceRules(config, draft)
	s.statusMu.RLock()
	backend := s.effectiveSettings.Backend
	s.statusMu.RUnlock()
	ratio, resolution := s.resolveRatioRule(ctx, rules.ratioRule(config.RatioTolerancePixels()), backend)
	if resolution.State != "resolved" {
		return SourceImageRules{}, nil, unresolvedRuleError(resolution)
	}
	return rules, ratio, nil
}

type WallhavenCheckRequest struct {
	Revision string                 `json:"revision"`
	Settings source.WallhavenConfig `json:"settings"`
	Rules    *SourceImageRules      `json:"image_rules,omitempty"`
}

func (s *Service) CheckWallhaven(ctx context.Context, req WallhavenCheckRequest) ([]source.SearchSample, error) {
	provider, ok := s.request.provider("wallhaven").(interface {
		Describe(context.Context) (source.Description, error)
		Check(context.Context, source.WallhavenConfig, *source.FilterHints, func(source.Dimensions) bool) ([]source.SearchSample, error)
	})
	if !ok {
		return nil, &Error{Code: "unsupported", Message: "Wallhaven is unavailable"}
	}
	rules, ratio, err := s.draftSearchRules(ctx, req.Revision, req.Rules)
	if err != nil {
		return nil, err
	}
	description, err := provider.Describe(ctx)
	if err != nil {
		return nil, &Error{Code: "unavailable", Message: "Wallhaven is unavailable"}
	}
	samples, err := provider.Check(ctx, req.Settings, discoveryFilter(rules, ratio, description.FilterHints), func(d source.Dimensions) bool {
		return rules.matches(ImageInfo{Width: d.Width, Height: d.Height}, ratio)
	})
	if err != nil {
		var failure *source.Error
		if errors.As(err, &failure) {
			return nil, &Error{Code: failure.Code, Message: failure.Message}
		}
		return nil, &Error{Code: "unavailable", Message: "Wallhaven could not complete the check"}
	}
	return samples, nil
}
