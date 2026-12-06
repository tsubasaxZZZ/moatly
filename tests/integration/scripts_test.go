//go:build integration

package integration

// moatly を起動して確かめる部分は testscript（testdata/*.txtar）で書く。ここは、その環境と足したコマンド。
//
// 足したコマンド:
//
//	batch add <名前> ok|ng <柵の中で実行するコマンド>   束に足す
//	batch run [moatly の引数...]                        束を 1 回の起動（moatly <引数> --shell -c <束>）で流し、
//	                                                    項目ごとに PASS/FAIL を出す。1 つでも FAIL なら失敗
//	[!] cexists <コンテナ>・netexists <ネットワーク>・volexists <ボリューム>   あるか
//	rt <ランタイムの引数...>                             コンテナランタイム（podman・docker）を動かす。出力は stdout で見る
//	capture <変数> <プログラム> [引数...]                プログラムの標準出力（前後の空白を除く）を変数に入れる
//	until <秒> <プログラム> [引数...]                    成功するまで 0.5 秒ごとに動かす（最大 <秒>）
//	waitrunning <ネットワーク>                            そのネットワークにつながるエージェントが動き出すまで待つ（最大 120 秒）
//
// 条件: [docker]（ランタイムが Docker）
//
// 項目の印: 1 つずつの項目は「# item: <名前>」の行（条件の付く項目は「# item [条件]: <名前>」）、束の項目は「batch add <名前>」の行。

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rogpeppe/go-internal/testscript"
)

// 利用者の環境から、testscript の中に渡す変数（ランタイムに届くために要るもの）。
var passEnv = []string{
	"USER", "LOGNAME", "XDG_RUNTIME_DIR", "XDG_CONFIG_HOME", "DBUS_SESSION_BUS_ADDRESS",
	"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CONFIG", "CONTAINER_HOST", "CONTAINER_CONNECTION", "CONTAINERS_CONF",
	"MOATLY_RUNTIME",
}

func runScript(t *testing.T, name string) {
	testscript.Run(t, testscript.Params{
		Files:              []string{filepath.Join("testdata", name+".txtar")},
		WorkdirRoot:        tmpRoot, // シンボリックリンクを解いた場所。消すのは TestMain（rootless の subuid のファイルも消す）
		ContinueOnError:    true,    // 1 つ落ちても、残りの項目も流して全部の結果を出す
		RequireUniqueNames: true,
		Setup:              setupScript,
		Cmds:               scriptCmds,
		Condition: func(cond string) (bool, error) {
			switch cond {
			case "docker":
				return rt.name == "docker", nil
			}
			return false, fmt.Errorf("unknown condition %q", cond)
		},
	})
}

func setupScript(e *testscript.Env) error {
	home, _ := os.UserHomeDir()
	e.Setenv("HOME", home) // podman・docker の接続先は利用者のホームの設定にある
	for _, k := range passEnv {
		if v, ok := os.LookupEnv(k); ok {
			e.Setenv(k, v)
		}
	}
	e.Setenv("ROOT", repoRoot)
	e.Setenv("RT", rt.name)
	e.Setenv("RT_HOST", rt.host)
	e.Setenv("MOATLY_CONFIG", filepath.Join(e.WorkDir, "config", "config.yaml"))
	data := filepath.Join(e.WorkDir, "data")
	e.Setenv("XDG_DATA_HOME", data)
	e.Values[batchKey{}] = &Batch{}

	// workdir.txtar: API キー（受けた Authorization を記録する偽物の LLM を 11998 で動かす）
	now := time.Now().Unix()
	e.Setenv("KEY", filepath.Join(data, "moatly", "llm", "key"))
	e.Setenv("SECRET", fmt.Sprintf("sk-moatly-test-%d", now))
	e.Setenv("SECRET2", fmt.Sprintf("sk-moatly-test2-%d", now))
	e.Setenv("SECRET3", fmt.Sprintf("sk-moatly-test3-%d", now))
	e.Setenv("SEND", `curl -sf --max-time 15 -X POST -H 'Authorization: Bearer agent-token' -d '{}' http://moatly-llm:11434/api/chat >/dev/null`)
	e.Setenv("HOST_PROXY", fmt.Sprintf("http://u:proxysecret-%d@proxy.invalid:3128", os.Getpid()))
	rh := relayHash("11998", "echo-model:1b")
	e.Setenv("RELAY_C", "moatly-llm-"+rh)
	e.Setenv("BACK_C", "moatly-llmup-"+rh)
	e.Setenv("PROXY_C", "moatly-proxy-"+setHash("", rh))
	e.Setenv("NET_C", "moatly-internal-"+setHash("", rh))
	return rt.keepStorage(data)
}

type batchKey struct{}

var scriptCmds = map[string]func(ts *testscript.TestScript, neg bool, args []string){
	"batch": func(ts *testscript.TestScript, neg bool, args []string) {
		b := ts.Value(batchKey{}).(*Batch)
		if neg || len(args) == 0 {
			ts.Fatalf("usage: batch add <name> ok|ng <cmd> | batch run [moatly args...]")
		}
		switch args[0] {
		case "add":
			if len(args) != 4 || (args[2] != "ok" && args[2] != "ng") {
				ts.Fatalf("usage: batch add <name> ok|ng <cmd>")
			}
			b.Add(args[1], args[2] == "ok", args[3])
		case "run":
			rs := b.Run(func(script string) (string, error) {
				err := ts.Exec("moatly", append(append([]string{}, args[1:]...), "--shell", "-c", script)...)
				return ts.ReadFile("stdout") + ts.ReadFile("stderr"), err
			})
			failed := 0
			for _, r := range rs {
				if r.Pass {
					ts.Logf("PASS  %s", r.Name)
				} else {
					ts.Logf("FAIL  %s\n      ↳ %s", r.Name, r.Detail)
					failed++
				}
			}
			if failed > 0 {
				ts.Fatalf("%d of %d items in the batch failed", failed, len(rs))
			}
		default:
			ts.Fatalf("batch: unknown subcommand %q", args[0])
		}
	},
	"cexists":   existsCmd("container", "inspect"),
	"netexists": existsCmd("network", "inspect"),
	"volexists": existsCmd("volume", "inspect"),
	"rt": func(ts *testscript.TestScript, neg bool, args []string) {
		err := ts.Exec(rt.name, args...)
		fmt.Fprint(ts.Stdout(), ts.ReadFile("stdout"))
		fmt.Fprint(ts.Stderr(), ts.ReadFile("stderr"))
		if neg != (err != nil) {
			ts.Fatalf("%s %s: %v", rt.name, strings.Join(args, " "), err)
		}
	},
	"capture": func(ts *testscript.TestScript, neg bool, args []string) {
		if neg || len(args) < 2 {
			ts.Fatalf("usage: capture <var> <program> [args...]")
		}
		prog := args[1]
		if prog == "rt" {
			prog = rt.name
		}
		ts.Check(ts.Exec(prog, args[2:]...))
		ts.Setenv(args[0], strings.TrimSpace(ts.ReadFile("stdout")))
	},
	"until": func(ts *testscript.TestScript, neg bool, args []string) {
		if neg || len(args) < 2 {
			ts.Fatalf("usage: until <seconds> <program> [args...]")
		}
		sec, err := strconv.ParseFloat(args[0], 64)
		ts.Check(err)
		prog := args[1]
		if prog == "rt" {
			prog = rt.name
		}
		if !waitFor(time.Duration(sec*float64(time.Second)), 500*time.Millisecond, func() bool { return ts.Exec(prog, args[2:]...) == nil }) {
			ts.Fatalf("%s did not succeed within %ss", strings.Join(args[1:], " "), args[0])
		}
	},
	"waitrunning": func(ts *testscript.TestScript, neg bool, args []string) {
		if neg || len(args) != 1 {
			ts.Fatalf("usage: waitrunning <network>")
		}
		if !waitFor(120*time.Second, 500*time.Millisecond, func() bool { return rt.runningOn(args[0]) }) {
			ts.Fatalf("no agent started on %s", args[0])
		}
	},
}

func existsCmd(kind ...string) func(ts *testscript.TestScript, neg bool, args []string) {
	return func(ts *testscript.TestScript, neg bool, args []string) {
		for _, a := range args {
			if got := rt.ok(append(kind, a)...); got == neg {
				ts.Fatalf("%s %s: exists=%v", kind[0], a, got)
			}
		}
	}
}
