package cli

// テストリスト（moatly --version）
//   [x] moatly --version で「moatly <版>」の 1 行が出て、起動しない
//   [x] リリースの版（ldflags で入れた v0.1.0 など）はそのまま出す
//   [x] ふだんのビルド（dev）は、build info の vcs.revision があれば短く添える
//   [x] vcs.modified が true なら -dirty を添える
//   [x] build info が無ければ dev だけ
//   [x] エージェントの名前のあとの --version はエージェントに渡す

import (
	"runtime/debug"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

func TestSetVersion_versionで版の1行が出て起動しない(t *testing.T) {
	cmd := NewCommand(func(launch.Options) error {
		t.Fatal("起動が呼ばれた")
		return nil
	}, func(bool) error { return nil })
	SetVersion(cmd, "v0.1.0")
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--version"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "moatly v0.1.0\n" {
		t.Errorf("出力 = %q, want %q", out.String(), "moatly v0.1.0\n")
	}
}

func TestSetVersion_エージェントの名前のあとのversionはエージェントに渡す(t *testing.T) {
	var got launch.Options
	cmd := NewCommand(func(o launch.Options) error { got = o; return nil }, func(bool) error { return nil })
	SetVersion(cmd, "v0.1.0")
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"goose", "--version"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got.Agent != "goose" || len(got.AgentArgs) != 1 || got.AgentArgs[0] != "--version" || out.Len() != 0 {
		t.Errorf("Options = %+v, 出力 = %q", got, out.String())
	}
}

func info(settings ...string) *debug.BuildInfo {
	bi := &debug.BuildInfo{}
	for i := 0; i+1 < len(settings); i += 2 {
		bi.Settings = append(bi.Settings, debug.BuildSetting{Key: settings[i], Value: settings[i+1]})
	}
	return bi
}

func TestVersionString_リリースの版はそのまま出す(t *testing.T) {
	got := VersionString("v0.1.0", info("vcs.revision", "0123456789abcdef"))
	if got != "v0.1.0" {
		t.Errorf("VersionString = %q, want v0.1.0", got)
	}
}

func TestVersionString_devにはvcs_revisionを短く添える(t *testing.T) {
	got := VersionString("dev", info("vcs.revision", "0123456789abcdef", "vcs.modified", "false"))
	if got != "dev (0123456789ab)" {
		t.Errorf("VersionString = %q, want %q", got, "dev (0123456789ab)")
	}
}

func TestVersionString_変更のあるツリーならdirtyを添える(t *testing.T) {
	got := VersionString("dev", info("vcs.modified", "true", "vcs.revision", "0123456789abcdef"))
	if got != "dev (0123456789ab-dirty)" {
		t.Errorf("VersionString = %q, want %q", got, "dev (0123456789ab-dirty)")
	}
}

func TestVersionString_build_infoが無ければdevだけ(t *testing.T) {
	for _, bi := range []*debug.BuildInfo{nil, info()} {
		if got := VersionString("dev", bi); got != "dev" {
			t.Errorf("VersionString(%v) = %q, want dev", bi, got)
		}
	}
}
