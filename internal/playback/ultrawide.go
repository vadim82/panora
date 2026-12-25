package playback

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/vadim82/panora/internal/source"
)

type UltrawideRequest struct {
	Action   string            `json:"action"`
	Revision string            `json:"revision,omitempty"`
	Snapshot string            `json:"snapshot,omitempty"`
	Offset   int               `json:"offset,omitempty"`
	Settings json.RawMessage   `json:"settings,omitempty"`
	Rules    *SourceImageRules `json:"image_rules,omitempty"`
	Prefix   string            `json:"prefix,omitempty"`
	ID       string            `json:"id,omitempty"`
}

type UltrawideResult struct {
	State     source.UltrawideState    `json:"state"`
	Check     *source.UltrawideResults `json:"check,omitempty"`
	Thumbnail string                   `json:"thumbnail,omitempty"`
}

func (s *Service) Ultrawide(ctx context.Context, q UltrawideRequest) (UltrawideResult, error) {
	var r UltrawideResult
	p, ok := s.request.provider(source.UltrawideID).(source.UltrawideEditor)
	if !ok {
		return r, &Error{Code: "unsupported", Message: "Ultrawide Wallpapers is unavailable"}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	var err error
	switch q.Action {
	case "status":
	case "refresh":
		if s.checkRetry(providerRetryKey(source.UltrawideID, "provider_metadata"), "") != nil {
			return r, &Error{Code: "rate_limited", Message: "Catalog refresh is waiting to retry"}
		}
		err = p.Refresh(ctx, true)
		if err == nil {
			s.wakeDiscovery()
		}
	case "thumbnail":
		r.Thumbnail, err = p.Thumbnail(ctx, q.ID, q.Snapshot)
	case "check", "tags":
		rules, ratio, e := s.draftSearchRules(ctx, q.Revision, q.Rules)
		if e != nil {
			return r, e
		}
		var prefix *string
		if q.Action == "tags" {
			v := strings.ToLower(strings.TrimSpace(q.Prefix))
			prefix = &v
		}
		if p.Status().Revision == "" && q.Action == "check" && q.Offset == 0 {
			err = p.Refresh(ctx, false)
		}
		if err == nil {
			var result source.UltrawideResults
			result, err = p.Check(ctx, q.Settings, q.Snapshot, q.Offset, prefix, func(d source.Dimensions) bool {
				return rules.matches(ImageInfo{Width: d.Width, Height: d.Height}, ratio)
			})
			r.Check = &result
		}
	default:
		return r, &Error{Code: "invalid_request", Message: "Unknown Ultrawide Wallpapers action"}
	}
	r.State = p.Status()
	if err == nil {
		return r, nil
	}
	var e *source.Error
	if errors.As(err, &e) {
		return r, &Error{Code: e.Code, Message: e.Message}
	}
	return r, &Error{Code: "unavailable", Message: "Ultrawide Wallpapers request failed"}
}
