package cli

import (
	"context"
	"encoding/json"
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
	var instance string
	var target playback.HistoryReference
	cmd := &cobra.Command{
		Use:       "image-action save|exclude",
		Short:     "Save or exclude the wallpaper observed by a shell popup",
		ValidArgs: []string{"save", "exclude"},
		Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 20*time.Second)
			defer cancel()
			outcome := "unconfirmed"
			if path, err := control.SocketPath(socket); err == nil {
				outcome = control.ApplyShellImageAction(ctx, path, args[0], instance, target)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(shellImageActionResult{1, instance, outcome})
		},
	}
	cmd.Flags().StringVar(&socket, "socket", "", "private service control socket")
	cmd.Flags().StringVar(&instance, "instance", "", "observed service instance")
	cmd.Flags().StringVar(&target.ID, "history", "", "observed history entry")
	cmd.Flags().Int64Var(&target.ImageID, "image-id", 0, "observed image ID")
	return cmd
}
