package main

import (
	"context"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
)

type UltrawideResponse struct {
	playback.UltrawideResult
	Error string `json:"error,omitempty"`
}

func (c *Client) Ultrawide(req playback.UltrawideRequest) UltrawideResponse {
	ctx, cancel := context.WithTimeout(c.ctx, 13*time.Second)
	defer cancel()
	result, err := control.Ultrawide(ctx, c.socket, req)
	if err != nil {
		return UltrawideResponse{Error: err.Error()}
	}
	return UltrawideResponse{UltrawideResult: result}
}
