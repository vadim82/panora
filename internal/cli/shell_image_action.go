package cli

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/spf13/cobra"
	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/playback"
)

type shellImageActionResult struct {
	Version  int    `json:"version"`
	Instance string `json:"instance_id"`
	Outcome  string `json:"outcome"`
}

func newShellImageActionCommand() *cobra.Command {
	var socket string
	var target playback.SaveWallpaperRequest
	cmd := &cobra.Command{
		Use:       "image-action save|exclude",
		Short:     "Save or exclude the wallpaper observed by a shell popup",
		ValidArgs: []string{"save", "exclude"},
		Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 20*time.Second)
			defer cancel()
			outcome := "unconfirmed"
			if target.Instance != "" && len(target.Instance) <= 128 &&
				playback.ValidHistoryReference(target.History) && target.ImageID > 0 {
				if path, err := control.SocketPath(socket); err == nil {
					outcome = runShellImageAction(ctx, path, args[0], target)
				}
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(shellImageActionResult{1, target.Instance, outcome})
		},
	}
	cmd.Flags().StringVar(&socket, "socket", "", "private service control socket")
	cmd.Flags().StringVar(&target.Instance, "instance", "", "observed service instance")
	cmd.Flags().StringVar(&target.History, "history", "", "observed history entry")
	cmd.Flags().Int64Var(&target.ImageID, "image-id", 0, "observed image ID")
	return cmd
}

func runShellImageAction(ctx context.Context, socket, action string, target playback.SaveWallpaperRequest) string {
	if action == "exclude" {
		status, err := control.ExcludeCurrent(ctx, socket, target.Instance, playback.HistoryReference{
			ID: target.History, ImageID: target.ImageID,
		})
		if err == nil && status.Version == 1 && status.InstanceID == target.Instance && status.CurrentExcluded {
			return "excluded"
		}
		return shellImageActionFailure(err)
	}
	config, err := control.ReadConfiguration(ctx, socket)
	if err != nil {
		return shellImageActionFailure(err)
	}
	target.Revision = config.Revision
	result, err := control.SaveWallpaper(ctx, socket, target)
	if err != nil || result.Version != 1 || result.Path == "" {
		return shellImageActionFailure(err)
	}
	if result.AlreadySaved {
		return "already_saved"
	}
	return "saved"
}

func shellImageActionFailure(err error) string {
	var failure *control.Error
	if errors.As(err, &failure) {
		switch failure.Code {
		case "save_folder", "image_unavailable", "busy", "current_changed", "instance_changed", "config_conflict":
			return failure.Code
		}
	}
	return "unconfirmed"
}
