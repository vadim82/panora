package control

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/vadim82/panora/internal/playback"
	"github.com/vadim82/panora/internal/source"
)

const wallhavenCheckRoute = "/v1/wallhaven/check"

type WallhavenCheck struct {
	Version int                   `json:"version"`
	Samples []source.SearchSample `json:"samples"`
}

func handleWallhavenCheck(ctx context.Context, w http.ResponseWriter, r *http.Request, service Service) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeAPIError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST to check Wallhaven results")
		return
	}
	if r.URL.RawQuery != "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "this endpoint takes no query parameters")
		return
	}
	reader, ok := service.(interface {
		CheckWallhaven(context.Context, playback.WallhavenCheckRequest) ([]source.SearchSample, error)
	})
	if !ok {
		writeServiceError(w, &Error{Code: "unsupported", Message: "Wallhaven is unavailable"})
		return
	}
	const limit = 16 << 10
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || len(body) > limit {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "invalid_request", "Wallhaven check exceeds its size limit")
		return
	}
	var req playback.WallhavenCheckRequest
	if decodeConfigurationEdit(body, &req) != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "provide a valid Wallhaven draft")
		return
	}
	operation, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	samples, err := reader.CheckWallhaven(operation, req)
	writeResult(w, WallhavenCheck{Version: APIVersion, Samples: samples}, err)
}

func CheckWallhaven(ctx context.Context, path string, query playback.WallhavenCheckRequest) (WallhavenCheck, error) {
	raw, err := json.Marshal(query)
	if err != nil {
		return WallhavenCheck{}, err
	}
	var result WallhavenCheck
	err = requestBody(ctx, path, http.MethodPost, wallhavenCheckRoute, raw, &result, 1<<20)
	return result, err
}
