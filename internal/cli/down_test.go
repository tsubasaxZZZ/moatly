package cli

// テストリスト（moatly down）
//   [x] moatly down はサブコマンドが先に取る（起動しない）
//   - moatly down --dry-run・引数を取らない: 最初の実装（cobra の NoArgs とフラグ）で効くのでテストは書かない
//   [x] help の例に moatly down が出る
//   [x] moatly down --images・--images --dry-run を渡す

import (
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

// runDown は、args でコマンドを実行し、down に渡されたフラグを返す。起動が呼ばれたら失敗にする。
func runDown(t *testing.T, args ...string) (got launch.DownOptions, called bool, err error) {
	t.Helper()
	cmd := NewCommand(func(launch.Options) error {
		t.Fatalf("起動が呼ばれた: %q", args)
		return nil
	}, func(bool) error { return nil })
	AddDown(cmd, func(o launch.DownOptions) error {
		got, called = o, true
		return nil
	})
	cmd.SetOut(&strings.Builder{})
	cmd.SetErr(&strings.Builder{})
	cmd.SetArgs(args)
	err = cmd.Execute()
	return got, called, err
}

func TestAddDown_downはサブコマンドが先に取る(t *testing.T) {
	if got, called, err := runDown(t, "down"); err != nil || !called || got != (launch.DownOptions{}) {
		t.Errorf("down: called = %v, got = %+v, err = %v", called, got, err)
	}
}

func TestAddDown_helpの例にmoatly_downが出る(t *testing.T) {
	cmd := NewCommand(func(launch.Options) error { return nil }, func(bool) error { return nil })
	AddDown(cmd, func(launch.DownOptions) error { return nil })
	if !strings.Contains(cmd.Example, "moatly down ") {
		t.Errorf("Example = %q, want moatly down の行", cmd.Example)
	}
}

func TestAddDown_imagesとdry_runを渡す(t *testing.T) {
	for _, c := range []struct {
		args []string
		want launch.DownOptions
	}{
		{[]string{"down", "--images"}, launch.DownOptions{Images: true}},
		{[]string{"down", "--images", "--dry-run"}, launch.DownOptions{Images: true, DryRun: true}},
	} {
		if got, called, err := runDown(t, c.args...); err != nil || !called || got != c.want {
			t.Errorf("%q: got = %+v, called = %v, err = %v, want %+v", c.args, got, called, err, c.want)
		}
	}
}
