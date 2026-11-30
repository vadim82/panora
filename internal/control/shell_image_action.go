package control

import (
	"context"
	"errors"

	"github.com/vadim82/panora/internal/playback"
)

// ApplyShellImageAction applies one explicit action to an observed accepted wallpaper.
// It never retries a mutation whose result could not be confirmed.
func ApplyShellImageAction(ctx context.Context, socket, action string, instance string, current playback.HistoryReference) string {
	if instance == "" || len(instance) > 128 || !playback.ValidHistoryReference(current.ID) || current.ImageID <= 0 {
		return "unconfirmed"
	}
	if action == "exclude" {
		status, err := ExcludeCurrent(ctx, socket, instance, current)
		if err == nil && status.Version == APIVersion && status.InstanceID == instance && status.CurrentExcluded {
			return "excluded"
		}
		return shellImageActionFailure(err)
	}
	if action != "save" {
		return "unconfirmed"
	}
	config, err := ReadConfiguration(ctx, socket)
	if err != nil {
		return shellImageActionFailure(err)
	}
	result, err := SaveWallpaper(ctx, socket, playback.SaveWallpaperRequest{
		Instance: instance, History: current.ID, ImageID: current.ImageID, Revision: config.Revision,
	})
	if err != nil || result.Version != APIVersion || result.Path == "" {
		return shellImageActionFailure(err)
	}
	if result.AlreadySaved {
		return "already_saved"
	}
	return "saved"
}

func shellImageActionFailure(err error) string {
	var failure *Error
	if errors.As(err, &failure) {
		switch failure.Code {
		case "save_folder", "image_unavailable", "busy", "current_changed", "instance_changed", "config_conflict":
			return failure.Code
		}
	}
	return "unconfirmed"
}
