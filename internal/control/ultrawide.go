package control

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/vadim82/panora/internal/playback"
)

const ultrawideRoute = "/v1/providers/ultrawide-wallpapers"

func handleUltrawide(ctx context.Context, w http.ResponseWriter, r *http.Request, service Service) bool {
	if r.URL.Path != ultrawideRoute {
		return false
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeAPIError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST for Ultrawide Wallpapers")
		return true
	}
	if r.URL.RawQuery != "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "this endpoint takes no query parameters")
		return true
	}
	editor, ok := service.(interface {
		Ultrawide(context.Context, playback.UltrawideRequest) (playback.UltrawideResult, error)
	})
	if !ok {
		writeServiceError(w, &Error{Code: "unsupported", Message: "Ultrawide Wallpapers is unavailable"})
		return true
	}
	const limit = 16 << 10
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || len(body) > limit {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "invalid_request", "Ultrawide Wallpapers request exceeds its size limit")
		return true
	}
	var req playback.UltrawideRequest
	if decodeConfigurationEdit(body, &req) != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "provide a valid Ultrawide Wallpapers request")
		return true
	}
	operation, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	result, err := editor.Ultrawide(operation, req)
	writeResult(w, struct {
		Version int `json:"version"`
		playback.UltrawideResult
	}{Version: APIVersion, UltrawideResult: result}, err)
	return true
}

func Ultrawide(ctx context.Context, path string, query playback.UltrawideRequest) (playback.UltrawideResult, error) {
	raw, err := json.Marshal(query)
	if err != nil {
		return playback.UltrawideResult{}, err
	}
	var result playback.UltrawideResult
	err = requestBody(ctx, path, http.MethodPost, ultrawideRoute, raw, &result, 1<<20)
	return result, err
}
