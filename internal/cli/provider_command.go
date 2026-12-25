package cli

import (
	"bufio"
	"bytes"
	"github.com/spf13/cobra"
	"os"

	"github.com/vadim82/panora/internal/source"
	"github.com/vadim82/panora/internal/sources/local"
	"github.com/vadim82/panora/internal/sources/wallhaven"
)

func newProviderCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "provider", Short: "Run a bundled provider or install a provider program"}
	cmd.AddCommand(&cobra.Command{
		Use: "local", Short: "Handle a local-folder provider request",
		Long: "Run the bundled local-files provider. Panora starts this command automatically.\nDirect use expects a JSON-RPC 2.0 request on stdin and writes its reply to stdout.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if os.Getenv("PANORA_LOCAL_SCAN") == "1" {
				var scan local.Scan
				defer scan.Close()
				reader := bufio.NewReaderSize(cmd.InOrStdin(), source.MaxRequestBytes)
				for {
					line, err := reader.ReadSlice('\n')
					if err != nil {
						return err
					}
					if err := source.Serve(cmd.Context(), local.Provider{Scan: &scan}, bytes.NewReader(line), cmd.OutOrStdout()); err != nil {
						return err
					}
				}
			}
			return source.Serve(cmd.Context(), local.Provider{}, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use: "wallhaven", Short: "Handle a Wallhaven metadata request", Args: cobra.NoArgs,
		Long: "Run the bundled Wallhaven provider. Expects a JSON-RPC 2.0 request on stdin.\nReturns public SFW image metadata on stdout; no originals are downloaded.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return source.Serve(cmd.Context(), wallhaven.New(), cmd.InOrStdin(), cmd.OutOrStdout())
		},
	})
	cmd.AddCommand(newProviderInstallCommand())
	return cmd
}
