package menubar

import (
	"context"
	"time"

	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
)

type ImageAction string

const (
	Save    ImageAction = "save"
	Exclude ImageAction = "exclude"
)

// ImageTarget identifies the accepted wallpaper shown by the popover.
type ImageTarget struct {
	Instance, History string
	ImageID           int64
}

func imageTarget(status control.Status) ImageTarget {
	if status.Current == nil {
		return ImageTarget{}
	}
	return ImageTarget{status.InstanceID, status.Current.ID, status.Current.ImageID}
}

func (t ImageTarget) valid() bool {
	return t.Instance != "" && len(t.Instance) <= 128 && playback.ValidHistoryReference(t.History) && t.ImageID > 0
}

func imageActionsAvailable(status control.Status) bool {
	return !status.SetupRequired && !status.Busy && !status.Uncertain && imageTarget(status).valid()
}

type ImageRequest struct {
	View   uint64
	Action ImageAction
	Target ImageTarget
}

func (s *Session) applyImageAction(ctx context.Context, request ImageRequest) string {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	target := request.Target
	return control.ApplyShellImageAction(ctx, s.socket, string(request.Action), target.Instance,
		playback.HistoryReference{ID: target.History, ImageID: target.ImageID})
}

func imageActionFeedback(action ImageAction, outcome string) string {
	switch outcome {
	case "saved":
		return "Wallpaper saved."
	case "already_saved":
		return "Already saved in your Save folder."
	case "save_folder":
		return "Choose a writable folder in Settings → Save folder."
	case "excluded":
		return "Excluded from future rotation."
	case "busy":
		return "Playback is busy. Try again when it finishes."
	case "current_changed":
		return "Wallpaper changed. Review the preview before trying again."
	case "instance_changed":
		return "Panora’s service changed. Reopen the menu and review the wallpaper."
	case "config_conflict":
		return "Settings changed. Check Settings → Save folder before trying again."
	case "image_unavailable":
		return "The full-resolution wallpaper is unavailable."
	default:
		if action == Save {
			return "Save unconfirmed. Check your Save folder before trying again."
		}
		return "Exclusion unconfirmed. Check History → Excluded before trying again."
	}
}
