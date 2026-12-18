package cli

import (
	"github.com/spf13/cobra"

	"github.com/canonical/sunbeam-watchtower/internal/adapter/primary/frontend"
	"github.com/canonical/sunbeam-watchtower/internal/adapter/primary/site"
)

func newSiteCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{Use: "site", Short: "Build a static dashboard site"}
	var dir string
	generate := &cobra.Command{
		Use:   "generate [dashboard ...]",
		Short: "Generate the site index and selected dashboards (default: all enabled)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return site.Generate(cmd.Context(), dir, opts.config.Site, args)
		},
	}
	generate.Flags().StringVar(&dir, "output-dir", "", "Directory to publish the site into")
	_ = generate.MarkFlagRequired("output-dir")
	cmd.AddCommand(withActionID(generate, frontend.ActionSiteGenerate))
	return cmd
}
