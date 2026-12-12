package cli

// テストリスト（moatly のコマンドの形。起動そのものは差し替える）
//   [x] 引数なしなら、初期値のエージェントで起動する
//   [x] --rw・-p（複数）を受け取る
//   [x] --out <フォルダ> を受け取る。--rw と一緒にも使える
//   [x] --help に --out の例が出る
//   [x] --force は無い（help に出ず、渡すと知らないフラグのエラー。2026-12-06 ユーザーが決めた）
//   [x] moatly <エージェント> [引数...]。エージェントの名前のあとのフラグはエージェントに渡す
//   [x] --shell でシェル、--shell -c '<cmd>' で 1 回だけ実行
//   [x] -c は --shell なしでは使えない
//   [x] --shell にエージェントの引数は付けられない（エージェントの名前だけは付けられる）
//   [x] --help で使い方（フラグと例）が出る
//   [x] 知らないフラグはエラー
//   [x] moatly doctor はサブコマンドが先に取る（起動しない）
//   [x] moatly doctor --json
//   [x] doctor の結果のエラー（問題あり）はそのまま返す
//   [x] サブコマンドを足しても moatly <エージェント> [引数...] は今のまま
//   [x] 補完のサブコマンド（completion）は足さない
//   [x] --help の 1 行目は、仕組みの言い方のコンセプト（外への道が無いコンテナ・出口は LLM と許した行き先だけ。2026-12-06 ユーザーが案 A を選んだ）
//   [x] Short（moatly help の一覧などに出る 1 行）も同じコンセプトを、1 行に収まる短い版で言う
//   [x] help に絶対の約束の言い方（never・safe）が無い

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

// parse は、args でコマンドを実行し、起動に渡された Options を返す。
func parse(t *testing.T, args ...string) (launch.Options, string, error) {
	t.Helper()
	var got launch.Options
	called := false
	cmd := NewCommand(func(o launch.Options) error {
		got, called = o, true
		return nil
	}, func(bool) error {
		t.Fatalf("doctor が呼ばれた: %q", args)
		return nil
	})
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	if err == nil && !called && !strings.Contains(strings.Join(args, " "), "-h") {
		t.Fatalf("起動が呼ばれなかった: %q", args)
	}
	return got, out.String(), err
}

func TestNewCommand_引数なしなら初期値のエージェントで起動する(t *testing.T) {
	got, _, err := parse(t)
	if err != nil || !reflect.DeepEqual(got, launch.Options{}) {
		t.Errorf("Options = %+v, %v, want 空", got, err)
	}
}

func TestNewCommand_rwとpを受け取る(t *testing.T) {
	got, _, err := parse(t, "--rw", "-p", "docs", "-p", "pypi")
	want := launch.Options{RW: true, Profiles: []string{"docs", "pypi"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Options = %+v, %v, want %+v", got, err, want)
	}
}

func TestNewCommand_エージェントの名前のあとのフラグはエージェントに渡す(t *testing.T) {
	got, _, err := parse(t, "--rw", "goose", "--resume", "-p", "x")
	want := launch.Options{RW: true, Agent: "goose", AgentArgs: []string{"--resume", "-p", "x"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Options = %+v, %v, want %+v", got, err, want)
	}
}

func TestNewCommand_shellとshell_c(t *testing.T) {
	got, _, err := parse(t, "--shell")
	if err != nil || !got.Shell || got.HasCommand {
		t.Errorf("--shell: Options = %+v, %v", got, err)
	}
	got, _, err = parse(t, "--shell", "-c", "echo hi")
	if err != nil || !got.Shell || !got.HasCommand || got.ShellCommand != "echo hi" {
		t.Errorf("--shell -c: Options = %+v, %v", got, err)
	}
	got, _, err = parse(t, "--shell", "goose")
	if err != nil || !got.Shell || got.Agent != "goose" {
		t.Errorf("--shell goose: Options = %+v, %v", got, err)
	}
}

func TestNewCommand_使えない組み合わせはエラー(t *testing.T) {
	for _, args := range [][]string{
		{"-c", "echo hi"},
		{"--shell", "goose", "extra"},
		{"--unknown"},
		{"--force"},
	} {
		if _, _, err := parse(t, args...); err == nil {
			t.Errorf("%q: error = nil, want エラー", args)
		}
	}
}

func TestNewCommand_helpで使い方が出る(t *testing.T) {
	_, out, err := parse(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"moatly [flags] [agent [agent args...]]", "--rw", "--profile", "--shell", "Examples:", "moatly doctor"} {
		if !strings.Contains(out, want) {
			t.Errorf("help に %q がない:\n%s", want, out)
		}
	}
	if strings.Contains(out, "--force") {
		t.Errorf("help に --force がある:\n%s", out)
	}
}

func TestNewCommand_helpの1行目はコンセプトを言う(t *testing.T) {
	_, out, err := parse(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	const want = "moatly runs an AI agent in a container with no route out: the only ways out are the LLM and the destinations you allow."
	if first := strings.SplitN(out, "\n", 2)[0]; first != want {
		t.Errorf("help の 1 行目 = %q, want %q", first, want)
	}
}

// runDoctor は、args でコマンドを実行し、doctor に渡された --json を返す。起動が呼ばれたら失敗にする。
func runDoctor(t *testing.T, result error, args ...string) (jsonOut, called bool, err error) {
	t.Helper()
	cmd := NewCommand(func(launch.Options) error {
		t.Fatalf("起動が呼ばれた: %q", args)
		return nil
	}, func(j bool) error {
		jsonOut, called = j, true
		return result
	})
	cmd.SetOut(&strings.Builder{})
	cmd.SetErr(&strings.Builder{})
	cmd.SetArgs(args)
	err = cmd.Execute()
	return jsonOut, called, err
}

func TestNewCommand_doctorはサブコマンドが先に取る(t *testing.T) {
	j, called, err := runDoctor(t, nil, "doctor")
	if err != nil || !called || j {
		t.Errorf("doctor: called = %v, json = %v, err = %v", called, j, err)
	}
}

func TestNewCommand_doctor_json(t *testing.T) {
	j, called, err := runDoctor(t, nil, "doctor", "--json")
	if err != nil || !called || !j {
		t.Errorf("doctor --json: called = %v, json = %v, err = %v", called, j, err)
	}
}

func TestNewCommand_doctorの結果のエラーはそのまま返す(t *testing.T) {
	problems := errors.New("2 problems found")
	if _, _, err := runDoctor(t, problems, "doctor"); !errors.Is(err, problems) {
		t.Errorf("err = %v", err)
	}
}

func TestNewCommand_補完のサブコマンドは足さない(t *testing.T) {
	got, _, err := parse(t, "completion")
	if err != nil || got.Agent != "completion" {
		t.Errorf("completion: Options = %+v, %v", got, err)
	}
}

func TestNewCommand_Shortもコンセプトを言う(t *testing.T) {
	cmd := NewCommand(func(launch.Options) error { return nil }, func(bool) error { return nil })
	const want = "Run an AI agent in a container with no route out except the LLM and the destinations you allow"
	if cmd.Short != want {
		t.Errorf("Short = %q, want %q", cmd.Short, want)
	}
}

func TestNewCommand_helpに絶対の約束の言い方が無い(t *testing.T) {
	_, out, err := parse(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"never", "safe"} {
		if strings.Contains(strings.ToLower(out), w) {
			t.Errorf("help に %q がある:\n%s", w, out)
		}
	}
}

func TestNewCommand_outを受け取りrwと一緒にも使える(t *testing.T) {
	got, _, err := parse(t, "--out", "/Users/alice/cases/12345-notes")
	if want := (launch.Options{Out: "/Users/alice/cases/12345-notes"}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Options = %+v, %v, want %+v", got, err, want)
	}
	got, _, err = parse(t, "--rw", "--out", "../notes", "goose")
	if want := (launch.Options{RW: true, Out: "../notes", Agent: "goose", AgentArgs: []string{}}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Options = %+v, %v, want %+v", got, err, want)
	}
}

func TestNewCommand_helpにoutの例が出る(t *testing.T) {
	_, out, err := parse(t, "--help")
	if err != nil || !strings.Contains(out, "--out") || !strings.Contains(out, "/out") {
		t.Errorf("help = %q, %v, want --out と /out の説明", out, err)
	}
}
