package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"
	"github.com/vadim82/panora/internal/control"
	"github.com/vadim82/panora/internal/shellview"
)

func newShellCommand() *cobra.Command {
	group := &cobra.Command{Use: "shell", Short: "Bounded adapters for a thin desktop shell client"}
	var socket string
	var preview, coverFlow bool
	command := &cobra.Command{
		Use: "snapshot", Short: "Print a versioned read-only shell snapshot as JSON", Args: cobra.NoArgs,
		Long: "Read playback status without starting a service or changing the desktop.\n--preview includes current-image details from status and requests a bounded cached PNG.\n--cover-flow also includes cached neighboring previews when available.\nA disconnected service is represented by connected:false, without raw service diagnostics.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := control.SocketPath(socket)
			result := shellview.Snapshot{Version: 1, Code: "service_unavailable"}
			if err == nil {
				result = shellview.Read(cmd.Context(), path, preview || coverFlow, coverFlow)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
		},
	}
	command.Flags().StringVar(&socket, "socket", "", "private service control socket")
	command.Flags().BoolVar(&preview, "preview", false, "include current-image details and a validated cached PNG when available")
	command.Flags().BoolVar(&coverFlow, "cover-flow", false, "include current-image details and up to three validated cached PNGs")
	group.AddCommand(command, newShellImageActionCommand())
	return group
}
