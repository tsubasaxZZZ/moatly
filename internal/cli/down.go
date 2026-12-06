package cli

import (
	"github.com/spf13/cobra"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

// AddDown は、moatly down（使われていない proxy・ネットワーク・llm を消す。--images でイメージも）を cmd に足す。
func AddDown(cmd *cobra.Command, down func(launch.DownOptions) error) {
	var opts launch.DownOptions
	c := &cobra.Command{
		Use:   "down [--images] [--dry-run]",
		Short: "Remove the proxies, networks and LLM relay that no running agent uses",
		Long: `Remove the proxies, networks and LLM relay that no running agent uses.
Those in use by a running agent are kept.
An agent whose moatly is gone (killed with kill -9, for example) is stopped first.
With --images, also remove the moatly images that no running agent uses
(they are rebuilt on the next run, which needs the internet).
Conversation history and settings are not touched.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return down(opts)
		},
	}
	c.Flags().BoolVar(&opts.DryRun, "dry-run", false, "only list what would be removed")
	c.Flags().BoolVar(&opts.Images, "images", false, "also remove the moatly images that no running agent uses")
	cmd.AddCommand(c)
	cmd.Example += "\n  moatly down                  remove the proxies and networks that no running agent uses"
}
