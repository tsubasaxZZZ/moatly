// Package cli は moatly のコマンドの形（引数とフラグ）を決める。
package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

const long = `moatly runs an AI agent in a container with no route out: the only ways out are the LLM and the destinations you allow.

The current folder is shown to the agent at /work (read-only unless --rw).
With --out <folder>, the agent can also write to that folder at /out.
The agent cannot reach the internet: only the destinations of the enabled
profiles (-p, or "profiles" in ~/.config/moatly/config.yaml) go through the proxy.
API keys stay outside the agent's container.`

const examples = `  moatly                       start the default agent (goose) in this folder
  moatly --rw                  let the agent write to this folder
  moatly --out ../1-notes      let the agent write its results to /out only
  moatly -p docs               also allow the destinations of the "docs" profile
  moatly goose --resume        pass arguments to the agent
  moatly --shell               open a shell inside the moatly
  moatly --shell -c 'ls /work' run one command inside the moatly
  moatly doctor                check that everything moatly needs is in place`

// NewCommand は moatly のコマンドを作る。run は、引数から決めた起動のしかたで起動する。
// doctor は moatly doctor を実行する（引数は --json）。
func NewCommand(run func(launch.Options) error, doctor func(jsonOut bool) error) *cobra.Command {
	var o launch.Options
	cmd := &cobra.Command{
		Use:           "moatly [flags] [agent [agent args...]]",
		Short:         "Run an AI agent in a container with no route out except the LLM and the destinations you allow",
		Long:          long,
		Example:       examples,
		SilenceUsage:  true,
		SilenceErrors: true,
		// サブコマンド（doctor）でない最初の引数はエージェントの名前
		Args: cobra.ArbitraryArgs,
		// 補完のサブコマンドは足さない（エージェントの名前とぶつかるため）
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
		RunE: func(cmd *cobra.Command, args []string) error {
			o.HasCommand = cmd.Flags().Changed("command")
			if o.HasCommand && !o.Shell {
				return errors.New("-c can only be used with --shell (e.g. moatly --shell -c 'ls /work')")
			}
			if len(args) > 0 {
				o.Agent = args[0]
				o.AgentArgs = args[1:]
			}
			if o.Shell && len(o.AgentArgs) > 0 {
				return errors.New("--shell takes no agent arguments; use --shell -c '<command>' to run a command")
			}
			return run(o)
		},
	}
	var jsonOut bool
	doc := &cobra.Command{
		Use:   "doctor [--json]",
		Short: "Check that everything moatly needs is in place (changes nothing)",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return doctor(jsonOut)
		},
	}
	doc.Flags().BoolVar(&jsonOut, "json", false, "print the result as JSON (for scripts and AI agents)")
	cmd.AddCommand(doc)
	f := cmd.Flags()
	// エージェントの名前のあとのフラグは、moatly ではなくエージェントに渡す
	f.SetInterspersed(false)
	f.BoolVar(&o.RW, "rw", false, "let the agent write to the current folder (read-only by default)")
	f.StringVar(&o.Out, "out", "", "let the agent write to this folder at /out (it must exist and be outside the current folder)")
	f.StringArrayVarP(&o.Profiles, "profile", "p", nil, "enable a profile (can be repeated)")
	f.BoolVar(&o.Shell, "shell", false, "open a shell inside the moatly instead of the agent")
	f.StringVarP(&o.ShellCommand, "command", "c", "", "with --shell: run this command once and exit")
	return cmd
}
