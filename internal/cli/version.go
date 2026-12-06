package cli

import (
	"runtime/debug"

	"github.com/spf13/cobra"
)

// SetVersion は、moatly --version で出す版を決める。
func SetVersion(cmd *cobra.Command, v string) {
	cmd.Version = v
	cmd.SetVersionTemplate("moatly {{.Version}}\n")
}

// VersionString は、--version に出す版。
func VersionString(v string, bi *debug.BuildInfo) string {
	if v != "dev" || bi == nil {
		return v
	}
	var rev, dirty string
	for _, s := range bi.Settings {
		switch {
		case s.Key == "vcs.revision":
			rev = s.Value[:min(12, len(s.Value))]
		case s.Key == "vcs.modified" && s.Value == "true":
			dirty = "-dirty"
		}
	}
	if rev == "" {
		return v
	}
	return v + " (" + rev + dirty + ")"
}
