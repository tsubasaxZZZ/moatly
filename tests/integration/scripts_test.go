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
//	signin <MCP の URL>                                  人がブラウザでサインインしたのと同じこと（moatly の mcpauth を、
//	                                                    リダイレクトをたどる偽のブラウザで動かす。置き場所は moatly mcp login と同じ）
//	relayenv <変数> <ポート> [insecure | ca <CA のファイル>]  このマシンの https の LLM（Ollama の形。https://localhost:<ポート>/v1、
//	                                                    model は echo-model:1b）の中継のハッシュを <変数> に、その内側のネットワークの
//	                                                    名前を <変数>_NET に入れる（moatly と同じ式。tls.txtar）
//
// 条件: [docker]（ランタイムが Docker）
//
// 項目の印: 1 つずつの項目は「# item: <名前>」の行（条件の付く項目は「# item [条件]: <名前>」）、束の項目は「batch add <名前>」の行。

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
	"github.com/tsubasaxZZZ/moatly/internal/mcpauth"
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
	// このマシンの LLM で起動するときのモデル。txtar で別の LLM に向けたあとは $LLM_MODEL に戻す
	e.Setenv("LLM_MODEL", llmModel)
	e.Setenv("MOATLY_LLM_MODEL", llmModel)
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

	// mcp.txtar: 外の MCP（偽物の MCP のサーバー echo-mcp を 11997 と 11995 で、偽物の LLM を 11996 で動かす）
	mh, lh := sha12("http://localhost:11997/mcp"), sha12("http://localhost:11995/mcp")
	e.Setenv("MCP_H", mh)
	e.Setenv("LOCKED_H", lh)
	ms, ls := svcHash("mcp", "http://localhost:11997/mcp"), svcHash("mcp", "http://localhost:11995/mcp")
	e.Setenv("MCP_SVC", ms)
	e.Setenv("LOCKED_SVC", ls)
	e.Setenv("MCP_TOKEN", filepath.Join(data, "moatly", "mcp", mh, "token"))
	e.Setenv("MCP_SECRET", fmt.Sprintf("mcp-moatly-test-%d", now))
	e.Setenv("MCP_NET", "moatly-internal-"+setHashSvc("", relayHash("11996", "echo-model:1b"), ms, ls))

	// oauth.txtar: 外の MCP の OAuth（偽の認可サーバーも演じる echo-mcp -oauth を 11993 と 11990 で、偽物の LLM を 11991 で動かす）
	oh := sha12("http://localhost:11993/mcp")
	e.Setenv("OAUTH_H", oh)
	e.Setenv("OAUTH_SVC", svcHash("mcp", "http://localhost:11993/mcp"))
	e.Setenv("OAUTH_PREFIX", fmt.Sprintf("moatly-oauth-test-%d", now))
	e.Setenv("OAUTH_TOKEN", filepath.Join(data, "moatly", "mcp", oh, "token"))
	e.Setenv("OAUTH_STATE", filepath.Join(data, "moatly", "mcp-oauth", oh, "state.json"))
	// cimd（11990）は Client ID Metadata Document だけを受ける
	ch := sha12("http://localhost:11990/mcp")
	e.Setenv("CIMD_H", ch)
	e.Setenv("CIMD_SVC", svcHash("mcp", "http://localhost:11990/mcp"))
	e.Setenv("CIMD_STATE", filepath.Join(data, "moatly", "mcp-oauth", ch, "state.json"))
	e.Setenv("CLIENT_METADATA", mcpauth.ClientMetadataURL)
	e.Setenv("OAUTH_NET", "moatly-internal-"+setHashSvc("", relayHash("11991", "echo-model:1b"), svcHash("mcp", "http://localhost:11993/mcp"), svcHash("mcp", "http://localhost:11990/mcp")))

	// otel.txtar: OpenTelemetry（偽物の OTLP の受け手 echo-otel を 11987 で、偽物の LLM を 11988 で動かす）
	th := svcHash("otel", "http://localhost:11987/api/public/otel")
	orh := relayHash("11988", "echo-model:1b")
	e.Setenv("OTEL_H", th)
	e.Setenv("OTEL_NET", "moatly-internal-"+setHashSvc("", orh, th))
	e.Setenv("NOOTEL_NET", "moatly-internal-"+setHash("", orh))
	e.Setenv("OTEL_AUTH", filepath.Join(data, "moatly", "otel", "auth"))
	// 認証のファイルの中身（moatly login otel が公開キーと秘密キーから作るものと同じ形）。OTEL_B64 は Basic のあとの部分
	b64 := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("pk-lf-moatly-test:sk-lf-moatly-test-%d", now)))
	e.Setenv("OTEL_B64", b64)
	e.Setenv("OTEL_BASIC", "Basic "+b64)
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
	"signin": func(ts *testscript.TestScript, neg bool, args []string) {
		if neg || len(args) != 1 {
			ts.Fatalf("usage: signin <mcp url>")
		}
		// 人の代わりのブラウザ: 認可の口を開き、127.0.0.1 のコールバックへのリダイレクトをたどる
		browser := func(u string) error {
			go func() {
				if resp, err := http.Get(u); err == nil {
					resp.Body.Close()
				}
			}()
			return nil
		}
		data := filepath.Join(ts.Getenv("XDG_DATA_HOME"), "moatly")
		si := mcpauth.SignIn{HTTP: &http.Client{Timeout: 15 * time.Second}, OpenBrowser: browser, Out: ts.Stdout(), Now: time.Now, Timeout: 30 * time.Second}
		ts.Check(si.Run(context.Background(), args[0], launch.MCPOAuthStore(data, args[0])))
	},
	"relayenv": func(ts *testscript.TestScript, neg bool, args []string) {
		usage := func() { ts.Fatalf("usage: relayenv <var> <port> [insecure | ca <file>]") }
		if neg || len(args) < 2 {
			usage()
		}
		// launch.Relay.Hash と同じ式: mode・上流・Host ヘッダー・prefix・model の行に、確かめない中継なら行 insecure を、
		// CA を足す中継なら行 ca:<CA の中身の SHA-256> を足す
		lines := fmt.Sprintf("ollama\nhttps://%s:%s\nlocalhost:%s\n/v1\necho-model:1b", rt.host, args[1], args[1])
		switch {
		case len(args) == 2:
		case len(args) == 3 && args[2] == "insecure":
			lines += "\ninsecure"
		case len(args) == 4 && args[2] == "ca":
			data, err := os.ReadFile(args[3])
			ts.Check(err)
			sum := sha256.Sum256(data)
			lines += "\nca:" + hex.EncodeToString(sum[:])
		default:
			usage()
		}
		h := sha12(lines)
		ts.Setenv(args[0], h)
		ts.Setenv(args[0]+"_NET", "moatly-internal-"+setHash("", h))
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
