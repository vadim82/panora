package main

import (
	"context"
	"net/http"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
)

func (c *Client) AddProviderInput(edit playback.ProviderInputEdit) SettingsResult {
	return c.editProviderInput(http.MethodPost, edit)
}

func (c *Client) UpdateProviderInput(edit playback.ProviderInputEdit) SettingsResult {
	return c.editProviderInput(http.MethodPatch, edit)
}

func (c *Client) RemoveProviderInput(edit playback.ProviderInputEdit) SettingsResult {
	return c.editProviderInput(http.MethodDelete, edit)
}

func (c *Client) editProviderInput(method string, edit playback.ProviderInputEdit) SettingsResult {
	return c.editConfiguration(func(ctx context.Context) (playback.Configuration, error) {
		return control.EditProviderInput(ctx, c.socket, method, edit)
	})
}

type ProviderSuggestions struct {
	Values []string `json:"values,omitempty"`
	Counts []int32  `json:"counts,omitempty"`
	Error  string   `json:"error,omitempty"`
}

func (c *Client) SuggestProviderInput(query control.ProviderSuggestRequest) ProviderSuggestions {
	ctx, cancel := context.WithTimeout(c.ctx, 2*time.Second)
	defer cancel()
	result, err := control.SuggestProviderInput(ctx, c.socket, query)
	if err != nil {
		return ProviderSuggestions{Error: "Provider suggestions are unavailable."}
	}
	return ProviderSuggestions{Values: result.Values, Counts: result.Counts}
}

type WallhavenCheckResponse struct {
	control.WallhavenCheck
	Error string `json:"error,omitempty"`
}

func (c *Client) CheckWallhaven(req playback.WallhavenCheckRequest) WallhavenCheckResponse {
	ctx, cancel := context.WithTimeout(c.ctx, 13*time.Second)
	defer cancel()
	result, err := control.CheckWallhaven(ctx, c.socket, req)
	if err != nil {
		return WallhavenCheckResponse{Error: err.Error()}
	}
	return WallhavenCheckResponse{WallhavenCheck: result}
}

type ProviderCountResponse struct {
	control.ProviderCountResult
	Error string `json:"error,omitempty"`
}

func (c *Client) CountProviderMatches(req playback.ProviderCountRequest, id string) ProviderCountResponse {
	ctx, cancel := context.WithTimeout(c.ctx, 11*time.Second)
	defer cancel()
	// Only the latest draft is visible. Release the provider worker even
	// when the previous check is still waiting on thumbnails.
	c.countMu.Lock()
	if c.cancelCount != nil {
		c.cancelCount()
	}
	c.countID = id
	c.cancelCount = cancel
	c.countMu.Unlock()
	result, err := control.CountProviderMatches(ctx, c.socket, req)
	if err != nil {
		return ProviderCountResponse{Error: err.Error()}
	}
	return ProviderCountResponse{ProviderCountResult: result}
}

// A delayed cancellation from an older draft must not stop a new check.
func (c *Client) CancelProviderCount(id string) bool {
	c.countMu.Lock()
	defer c.countMu.Unlock()
	if c.countID != id || c.cancelCount == nil {
		return false
	}
	c.cancelCount()
	c.cancelCount = nil
	c.countID = ""
	return true
}

func (c *Client) ProviderSamples(token, id string) control.ProviderSamplesResult {
	ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
	defer cancel()
	c.countMu.Lock()
	if c.countID != id || c.cancelCount == nil {
		c.countMu.Unlock()
		return control.ProviderSamplesResult{}
	}
	c.cancelCount = cancel
	c.countMu.Unlock()
	result, err := control.ProviderSamples(ctx, c.socket, token)
	if err != nil {
		return control.ProviderSamplesResult{}
	}
	return result
}
