package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/vadim82/panora/internal/playback"
	"github.com/vadim82/panora/internal/source"
)

const (
	providerInputRoute   = "/v1/configuration/inputs"
	providerSamplesRoute = "/v1/providers/samples"
	providerCountRoute   = "/v1/providers/count"
	providerSuggestRoute = "/v1/providers/suggest"
)

type providerInputService interface {
	ProviderSamples(context.Context, string) []source.SearchSample
	CountProviderMatches(context.Context, playback.ProviderCountRequest) (playback.ProviderCount, error)
	AddProviderInput(context.Context, playback.ProviderInputEdit) (playback.Configuration, error)
	UpdateProviderInput(context.Context, playback.ProviderInputEdit) (playback.Configuration, error)
	RemoveProviderInput(context.Context, playback.ProviderInputEdit) (playback.Configuration, error)
	SuggestProviderInput(context.Context, string, source.SuggestParams) (source.SuggestionResult, error)
}

type ProviderSuggestRequest struct {
	ProviderID string `json:"provider_id"`
	source.SuggestParams
}

// The native bridge and socket both require an explicit string prefix.
// The empty string requests popular suggestions, while omission is invalid.
func (query *ProviderSuggestRequest) UnmarshalJSON(data []byte) error {
	var wire struct {
		ProviderID string  `json:"provider_id"`
		Field      string  `json:"field"`
		Prefix     *string `json:"prefix"`
		Limit      int     `json:"limit"`
	}
	if err := decodeConfigurationEdit(data, &wire); err != nil {
		return err
	}
	if wire.Prefix == nil {
		return errors.New("missing suggestion prefix")
	}
	query.ProviderID = wire.ProviderID
	query.SuggestParams = source.SuggestParams{Field: wire.Field, Prefix: *wire.Prefix, Limit: wire.Limit}
	return nil
}

type ProviderSuggestResult struct {
	Version int `json:"version"`
	source.SuggestionResult
}

func handleProviderEditor(ctx context.Context, w http.ResponseWriter, r *http.Request, service Service) bool {
	samples := r.URL.Path == providerSamplesRoute
	count := r.URL.Path == providerCountRoute
	suggest := r.URL.Path == providerSuggestRoute
	editRoute := r.URL.Path == providerInputRoute
	if !samples && !suggest && !count && !editRoute {
		return false
	}
	if r.Method != http.MethodPost && (!editRoute || r.Method != http.MethodPatch && r.Method != http.MethodDelete) {
		allowed := "POST, PATCH, DELETE"
		if !editRoute {
			allowed = "POST"
		}
		w.Header().Set("Allow", allowed)
		writeAPIError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use "+allowed+" for this endpoint")
		return true
	}
	if r.URL.RawQuery != "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "this endpoint takes no query parameters")
		return true
	}
	editor, ok := service.(providerInputService)
	if !ok {
		writeServiceError(w, &Error{Code: "unsupported", Message: "this service does not support installed provider editors"})
		return true
	}
	limit := int64(16384)
	if suggest || samples {
		limit = 1024
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || int64(len(body)) > limit {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "invalid_request", "provider editor request exceeds its size limit")
		return true
	}
	if samples {
		var req sampleRequest
		if decodeConfigurationEdit(body, &req) != nil || req.Token == "" {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "provide the sample token from a draft check")
			return true
		}
		writeResult(w, ProviderSamplesResult{Version: APIVersion, Samples: editor.ProviderSamples(ctx, req.Token)}, nil)
		return true
	}
	if count {
		var req playback.ProviderCountRequest
		if decodeConfigurationEdit(body, &req) != nil || !source.ValidExternalID(req.ProviderID) || req.Revision == "" || len(req.Settings) == 0 {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "provide a provider ID, revision and settings")
			return true
		}
		result, err := editor.CountProviderMatches(ctx, req)
		writeResult(w, ProviderCountResult{Version: APIVersion, ProviderCount: result}, err)
		return true
	}
	if suggest {
		var query ProviderSuggestRequest
		if json.Unmarshal(body, &query) != nil || !source.ValidExternalID(query.ProviderID) || !query.SuggestParams.Valid() {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "provide a provider ID, field, prefix and limit")
			return true
		}
		queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		suggestions, err := editor.SuggestProviderInput(queryCtx, query.ProviderID, query.SuggestParams)
		if err != nil || !suggestions.Valid(query.Limit) {
			writeServiceError(w, &Error{Code: "unavailable", Message: "provider suggestions are unavailable"})
		} else {
			_ = json.NewEncoder(w).Encode(ProviderSuggestResult{Version: APIVersion, SuggestionResult: suggestions})
		}
		return true
	}
	var edit playback.ProviderInputEdit
	if decodeConfigurationEdit(body, &edit) != nil || edit.Revision == "" || edit.ProviderID == "" ||
		(r.Method == http.MethodPost) != (edit.ID == "") ||
		r.Method == http.MethodDelete && (edit.Name != nil || edit.Enabled != nil || edit.Values != nil || edit.ImageRules != nil || edit.InheritRules != nil) {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "provide a revision, provider ID and the settings supported by this method")
		return true
	}
	var result playback.Configuration
	switch r.Method {
	case http.MethodPost:
		result, err = editor.AddProviderInput(ctx, edit)
	case http.MethodPatch:
		result, err = editor.UpdateProviderInput(ctx, edit)
	case http.MethodDelete:
		result, err = editor.RemoveProviderInput(ctx, edit)
	}
	writeResult(w, result, err)
	return true
}

func EditProviderInput(ctx context.Context, path, method string, edit playback.ProviderInputEdit) (playback.Configuration, error) {
	return editConfiguration(ctx, path, method, providerInputRoute, edit)
}

func SuggestProviderInput(ctx context.Context, path string, query ProviderSuggestRequest) (ProviderSuggestResult, error) {
	raw, err := json.Marshal(query)
	if err != nil {
		return ProviderSuggestResult{}, err
	}
	var result ProviderSuggestResult
	err = requestBody(ctx, path, http.MethodPost, providerSuggestRoute, raw, &result, 8192)
	if err == nil && !result.Valid(query.Limit) {
		return ProviderSuggestResult{}, &Error{Code: "unavailable", Message: "provider returned invalid suggestions"}
	}
	return result, err
}

type ProviderCountResult struct {
	Version int `json:"version"`
	playback.ProviderCount
}

func CountProviderMatches(ctx context.Context, path string, req playback.ProviderCountRequest) (ProviderCountResult, error) {
	// The strict rules decoder rejects null, including a nil slice encoded by Go.
	if req.Rules != nil && req.Rules.RatioPresets == nil {
		rules := *req.Rules
		rules.RatioPresets = []string{}
		req.Rules = &rules
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return ProviderCountResult{}, err
	}
	var result ProviderCountResult
	err = requestBody(ctx, path, http.MethodPost, providerCountRoute, raw, &result, source.MaxResponseBytes)
	return result, err
}

type sampleRequest struct {
	Token string `json:"sample_token"`
}

type ProviderSamplesResult struct {
	Version int                   `json:"version"`
	Samples []source.SearchSample `json:"samples,omitempty"`
}

func ProviderSamples(ctx context.Context, path, token string) (ProviderSamplesResult, error) {
	raw, err := json.Marshal(sampleRequest{Token: token})
	if err != nil {
		return ProviderSamplesResult{}, err
	}
	var result ProviderSamplesResult
	err = requestBody(ctx, path, http.MethodPost, providerSamplesRoute, raw, &result, source.MaxResponseBytes)
	return result, err
}
