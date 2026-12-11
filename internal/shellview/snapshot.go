// Package shellview projects read-only service snapshots for thin shell clients.
package shellview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
)

// Snapshot is the bounded shell view. It omits filesystem paths, raw provider
// diagnostics and private configuration.
type Snapshot struct {
	Version              int        `json:"version"`
	Connected            bool       `json:"connected"`
	Code                 string     `json:"code,omitempty"`
	InstanceID           string     `json:"instance_id,omitempty"`
	Paused               bool       `json:"paused"`
	Busy                 bool       `json:"busy"`
	Uncertain            bool       `json:"uncertain"`
	SetupRequired        bool       `json:"setup_required"`
	ConfigurationInvalid bool       `json:"configuration_invalid,omitempty"`
	CanPrevious          bool       `json:"can_previous"`
	CurrentExcluded      bool       `json:"current_excluded,omitempty"`
	Warning              bool       `json:"warning"`
	WarningProvider      string     `json:"warning_provider,omitempty"`
	NextAt               *time.Time `json:"next_at,omitempty"`
	Image                *Image     `json:"image,omitempty"`
	FlowRevision         string     `json:"flow_revision,omitempty"`
	Flow                 *Flow      `json:"flow,omitempty"`
	PreviewRetry         bool       `json:"preview_retry,omitempty"`
}

type Image struct {
	PreviewRevision string `json:"preview_revision,omitempty"`
	Retry           bool   `json:"retry"`
	ID              string `json:"id"`
	HistoryID       string `json:"history_id"`
	Title           string `json:"title"`
	Origin          string `json:"origin"`
	SourceName      string `json:"source_name,omitempty"`
	Width           int    `json:"width,omitempty"`
	Height          int    `json:"height,omitempty"`
	PreviewState    string `json:"preview_state"`
	DataURI         string `json:"data_uri,omitempty"`
}

type Flow struct {
	PreviousRetry bool      `json:"previous_retry,omitempty"`
	NextRetry     bool      `json:"next_retry,omitempty"`
	Previous      *Neighbor `json:"previous,omitempty"`
	Next          *Neighbor `json:"next,omitempty"`
}

type Neighbor struct {
	ID        string `json:"id"`
	HistoryID string `json:"history_id,omitempty"`
	DataURI   string `json:"data_uri"`
}

// Read obtains status and any requested cached previews within one shared deadline.
func Read(ctx context.Context, path string, preview, coverFlow bool) Snapshot {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	status, err := control.Request(ctx, path, "")
	if err != nil {
		return Snapshot{Version: 1, Code: "service_unavailable"}
	}
	result := projectShellStatus(status)
	if !result.Connected || !preview || result.Image == nil {
		return result
	}
	result.Image.PreviewState = "unavailable"
	thumbnail, err := control.ReadPreview(ctx, path, status.Current.ImageID)
	result.Image.Retry = retryablePreview(err)
	result.PreviewRetry = result.Image.Retry
	if err == nil && thumbnail.Available {
		if (status.CurrentPreviewContent == "" || thumbnail.ContentRevision == status.CurrentPreviewContent) &&
			validShellPreview(thumbnail, status.Current.ImageID) {
			result.Image.PreviewState = "available"
			result.Image.DataURI = "data:image/png;base64," + base64.StdEncoding.EncodeToString(thumbnail.Data)
		} else {
			result.Image.PreviewState = "invalid"
		}
	}
	var retryFlow bool
	if coverFlow {
		result.Flow, retryFlow = readShellFlow(ctx, path, status)
	}
	// The service/image may have changed while the preview was read.
	// Discard all old detail data; the client can request the new identity once.
	latest, err := control.Request(ctx, path, "")
	if err != nil {
		return Snapshot{Version: 1, Code: "service_unavailable"}
	}
	if latest.InstanceID != status.InstanceID || latest.Current == nil ||
		latest.Current.ID != status.Current.ID || latest.Current.ImageID != status.Current.ImageID ||
		latest.CurrentPreviewContent != status.CurrentPreviewContent {
		return projectShellStatus(latest)
	}
	// Apply the newest pause/busy/warning state while retaining matched details.
	fresh := projectShellStatus(latest)
	if fresh.Connected {
		fresh.Image = result.Image
		fresh.PreviewRetry = result.PreviewRetry
		labelShellImage(fresh.Image, latest.CurrentImage)
		if fresh.FlowRevision == result.FlowRevision {
			fresh.Flow = result.Flow
			fresh.PreviewRetry = fresh.PreviewRetry || retryFlow
		}
	}
	return fresh
}

func labelShellImage(image *Image, entry *playback.CurrentImage) {
	if entry == nil {
		return
	}
	switch entry.Provider {
	case "local", "omarchy":
		image.Origin = "Local folders"
		if entry.Provider == "omarchy" {
			image.Origin = "Omarchy theme"
		}
		if entry.OriginalPath != "" {
			image.Title = shellText(filepath.Base(entry.OriginalPath), 256)
		}
	case "wallhaven":
		image.Origin = "Wallhaven"
		image.Title = "Wallhaven " + shellText(entry.Image, 128)
	default:
		if name := shellText(entry.ProviderName, 128); strings.TrimSpace(name) != "" {
			image.Origin = name
		} else if entry.Provider != "" {
			image.Origin = shellText(entry.Provider, 128)
		}
	}
	name := strings.TrimSpace(shellText(entry.SourceName, 128))
	if !strings.EqualFold(name, image.Origin) {
		image.SourceName = name
	}
	if entry.Dimensions != nil && entry.Dimensions.Width > 0 && entry.Dimensions.Height > 0 {
		image.Width, image.Height = entry.Dimensions.Width, entry.Dimensions.Height
	}
}

func retryablePreview(err error) bool {
	var failure *control.Error
	return errors.Is(err, context.DeadlineExceeded) ||
		errors.As(err, &failure) && (failure.Code == "busy" || failure.Code == "timeout")
}

func readShellFlow(ctx context.Context, path string, status playback.Status) (*Flow, bool) {
	flow := &Flow{}
	if status.Uncertain || status.SetupRequired || status.LastError != nil {
		return flow, false
	}
	flow.Previous, flow.PreviousRetry = readShellNeighbor(ctx, path, status.PreviousHistory)
	next := status.ForwardHistory
	if status.PreparedNextImageID > 0 && (next == nil || next.ImageID != status.PreparedNextImageID ||
		next.ContentRevision != status.PreparedNextPreviewContent) {
		next = &playback.HistoryReference{ImageID: status.PreparedNextImageID, ContentRevision: status.PreparedNextPreviewContent}
	}
	flow.Next, flow.NextRetry = readShellNeighbor(ctx, path, next)
	return flow, flow.PreviousRetry || flow.NextRetry
}

func readShellNeighbor(ctx context.Context, path string, ref *playback.HistoryReference) (*Neighbor, bool) {
	if ref == nil || ref.ImageID <= 0 || len(ref.ID) > 64 {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var thumbnail playback.ImagePreview
	var err error
	if ref.ID == "" {
		thumbnail, err = control.ReadPreview(ctx, path, ref.ImageID)
	} else {
		thumbnail, err = control.ReadNeighborPreview(ctx, path, ref.ImageID, ref.ID)
	}
	if err != nil || !thumbnail.Available || (ref.ContentRevision != "" && thumbnail.ContentRevision != ref.ContentRevision) ||
		!validShellPreview(thumbnail, ref.ImageID) {
		return nil, retryablePreview(err)
	}
	return &Neighbor{
		ID: strconv.FormatInt(ref.ImageID, 10), HistoryID: ref.ID,
		DataURI: "data:image/png;base64," + base64.StdEncoding.EncodeToString(thumbnail.Data),
	}, false
}

// Hash only the fields that scope preview reuse. The status-only snapshot
// remains small and exposes neither raw configuration nor cache identifiers.
func shellFlowRevision(status playback.Status) string {
	var sourceName, providerName string
	if status.CurrentImage != nil {
		sourceName, providerName = status.CurrentImage.SourceName, status.CurrentImage.ProviderName
	}
	data, _ := json.Marshal(struct {
		Current, Theme, Config, Backend string
		SourceName, ProviderName        string
		PreparedContent                 string
		PreparedID                      int64
		Prepared, History               uint64
		Previous, Forward               *playback.HistoryReference
		Unavailable                     bool
	}{
		Current: status.CurrentPreviewContent, Theme: status.OmarchyThemeRevision,
		Config: status.PreparedNextConfigRevision, Backend: status.Backend,
		SourceName: sourceName, ProviderName: providerName,
		PreparedContent: status.PreparedNextPreviewContent, PreparedID: status.PreparedNextImageID,
		Prepared: status.PreparedNextRevision, History: status.HistoryPreviewRevision,
		Previous: status.PreviousHistory, Forward: status.ForwardHistory,
		Unavailable: status.Uncertain || status.SetupRequired || status.LastError != nil,
	})
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// Only label an unambiguous source warning. Never pass provider diagnostics
// or user-configured names through the compact shell view.
func warningProvider(status playback.Status) string {
	if len(status.RefreshWarnings) == 0 || len(status.Warnings) > 0 || status.LastError != nil || status.ConfigurationInvalid {
		return ""
	}
	var id string
	for _, provider := range status.Providers {
		if provider.State != "failed" {
			continue
		}
		if id != "" {
			return ""
		}
		id = provider.ID
	}
	switch id {
	case "wallhaven":
		return "Wallhaven"
	case "alpha-coders":
		return "Alpha Coders"
	case "local":
		return "Local folders"
	}
	return ""
}

func projectShellStatus(status playback.Status) Snapshot {
	if status.Version != 1 || status.InstanceID == "" || len(status.InstanceID) > 128 ||
		status.HistoryLength < 0 || status.HistoryLength > playback.HistoryLimit ||
		status.HistoryCursor < -1 || status.HistoryCursor >= max(status.HistoryLength, 1) {
		return Snapshot{Version: 1, Code: "invalid_status"}
	}
	result := Snapshot{Version: 1, Connected: true, InstanceID: status.InstanceID,
		Paused: status.Paused, Busy: status.Busy, Uncertain: status.Uncertain,
		SetupRequired: status.SetupRequired, CanPrevious: status.HistoryCursor > 0,
		CurrentExcluded: status.CurrentExcluded, ConfigurationInvalid: status.ConfigurationInvalid,
		WarningProvider: warningProvider(status),
		Warning:         len(status.Warnings) > 0 || len(status.RefreshWarnings) > 0 || status.LastError != nil,
		NextAt:          status.NextAt}
	if status.Current != nil {
		if status.Current.ImageID <= 0 || status.Current.ID == "" || len(status.Current.ID) > 64 {
			return Snapshot{Version: 1, Code: "invalid_status"}
		}
		result.FlowRevision = shellFlowRevision(status)
		digest := sha256.Sum256([]byte(status.CurrentPreviewContent))
		result.Image = &Image{PreviewRevision: hex.EncodeToString(digest[:]), ID: strconv.FormatInt(status.Current.ImageID, 10),
			HistoryID: status.Current.ID, Title: "Accepted image", Origin: "Configured source", PreviewState: "not_requested"}
	}
	return result
}

func validShellPreview(preview playback.ImagePreview, id int64) bool {
	if preview.Version != 1 || preview.ImageID != id || preview.MIMEType != "image/png" ||
		len(preview.Data) == 0 || len(preview.Data) > playback.MaxPreviewBytes {
		return false
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(preview.Data))
	if err != nil || format != "png" || config.Width != preview.Width || config.Height != preview.Height ||
		config.Width < 1 || config.Height < 1 || config.Width > playback.MaxPreviewDimension || config.Height > playback.MaxPreviewDimension {
		return false
	}
	_, err = png.Decode(bytes.NewReader(preview.Data))
	return err == nil
}

func shellText(value string, limit int) string {
	value = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, value)
	return string([]rune(value)[:min(len([]rune(value)), limit)])
}
