package doctor

// テストリスト（moatly doctor: 何も変えずに、動かすのに要るものがそろっているかを確かめる）
//   config
//   [x] 設定ファイルが無ければ ok で "not found; using defaults"（パスは ~ で短くする）
//   [x] 設定ファイルを読めれば ok でパス
//   [x] 形が違えば fail でエラーの文と fix
//   [x] エージェントの定義の誤り（予約した名前 doctor など）は、起動と同じ検証で fail
//   [x] 知らないプロファイルは fail（Resolve が拒むので最初から通る。設定に問題があるときの skip のテストで使う）
//   [x] 設定の失敗はどれも needs_human（設定ファイルは人のもの。docs/setup-for-agents.md）
//   runtime
//   [x] 見つかれば "podman 6.2.0 (/opt/podman/bin/podman)"
//   [x] 版が取れなければパスだけ
//   [x] 見つからなければ fail、fix は OS ごとの入れ方、needs_human
//   [x] machine を見ないとき（Linux・Docker）は、ランタイムにつながらなければ fail（起動の案内）
//   [x] サーバー（エンジン）の版が下限（Docker 28・Podman 6）より古ければ fail（更新の案内、needs_human）
//   [x] つながらなければ、手元の命令の版で下限を見る（読めなければ見ない）
//   machine
//   [x] Linux・Docker では skip
//   [x] 動いていて rootful なら ok "podman machine running (rootful)"
//   [x] rootless なら ok に "(rootless; not the tested setup)"
//   [x] 止まっていれば fail（podman machine start、needs_human）
//   [x] 無ければ fail（podman machine init --rootful、needs_human）
//   llm
//   [x] Ollama なら ok "http://localhost:11434 (Ollama)"
//   [x] Ollama でなく届けば ok "(OpenAI-compatible)"
//   [x] 届かなければ fail（Ollama を起動する案内、needs_human）
//   [x] llm.url の形が違えば config だけ fail（llm は skip。二重に数えない）
//   [x] 外の LLM で remote_approved が合わなければ fail（設定の書き方、needs_human）。問い合わせない
//   [x] llm.insecure_skip_verify なら、llm と model の問い合わせも証明書を確かめない（中継と同じ）。書かなければ確かめる
//   [x] llm.ca_file なら、llm と model の問い合わせも同じ CA を足して確かめる（中継と同じ）
//   [x] llm.ca_file なら、llm は ok で、詳細に CA を足していることを出す（警告ではない。確かめは保たれている）
//   [x] llm.ca_file のファイルが無い・PEM の証明書が無い・シンボリックリンクなら、llm は fail（needs_human）で、LLM には問い合わせない
//   [x] llm.insecure_skip_verify なら、llm は ok のまま（人が選んだ設定なので問題に数えない）で、詳細に ⚠ と、AI エージェントが書かない行であることを出す
//   model
//   [x] Ollama で /api/tags にあれば ok、無ければ fail（ollama pull、大きなダウンロード、needs_human）
//   [x] タグを省いたモデル名は :latest と同じとみなす
//   [x] OpenAI 互換なら /v1/models にあるか。無ければ fix は llm.model を直す（設定ファイルなので needs_human）
//   [x] 一覧を取れない（届かない・500・JSON が読めない）なら skip で、理由をそのまま出す
//   [x] 一覧に 401・403 が返れば（キーが要る）skip で、doctor はキーを使わないので llm.model は自分で確かめる、と出す（fix なし・needs_human でない）
//   [x] LLM に届かなければ skip
//   api key
//   [x] ローカルの Ollama でファイルが無ければ skip "not needed (local Ollama)"
//   [x] キーが要る形でファイルが無ければ skip "not set (needed only if your LLM requires a key)"
//   [x] キーが要る形でファイルが無ければ fix は moatly login llm（人が打つので needs_human）
//   [x] キーのフォルダ（<置き場所>/llm）がリンクなら fail（起動はフォルダをマウントするので、起動と同じく止める）
//   [x] ファイルが 0600 なら ok
//   [x] 権限が広ければ fail（chmod 600 <path>, or save it again with moatly login llm）
//   [x] リンクなら fail
//   [x] キーの中身は読まない（Host に Lstat しか渡さない作りで守る。テストは書かない）
//   profiles
//   [x] 有効なものが無ければ skip "none enabled"
//   [x] 有効なものの名前と、宛先・ツールの数
//   mcp
//   [x] 使う MCP が無ければ skip "none"
//   [x] 使う MCP の名前とトークンの有無を出す（中身は読まない）
//   [x] トークンの権限が広ければ fail（chmod 600、または moatly mcp login <名前> --token。needs_human）
//   [x] 設定に問題があれば skip
//   [x] サインイン済み（OAuth）なら oauth と期限の目安（W42）
//   [x] サインインの状態のファイルの権限が広ければ fail（chmod 600、または moatly mcp login <名前>。needs_human）
//   [x] 期限が切れてリフレッシュトークンも無ければ fail（moatly mcp login <名前>。needs_human）
//   otel
//   [x] otel: が無ければ skip "off"
//   [x] 送り先・このマシンか外か・信号・認証の有無を出す（ok）
//   [x] 認証のファイルの権限が広ければ fail（chmod 600、または moatly login otel。needs_human）
//   [x] 設定に問題があれば skip
//   images
//   [x] 今の定義で作られていれば ok
//   [x] 無ければ skip "not built yet (...)"、古ければ skip "out of date (...)"
//   [x] ランタイムにつながらなければ skip
//   全体
//   [x] 10 個を決まった順で返す（2026-12-07 に mcp を、2026-12-13 に otel を足した）
//   [x] fail が 1 つでもあれば ok は false
//   [x] ランタイムには、読むだけの命令しか送らない（作る・消す・起動しない）
//   出力
//   [x] 文字の出力: 印・名前・詳細、fix の行、needs_human には (ask the user first)、最後の行
//   [x] --json の形

import (
	"encoding/pem"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
	"github.com/tsubasaxZZZ/moatly/internal/mcpauth"
	"github.com/tsubasaxZZZ/moatly/internal/runtime"
)

// fakeEngine は、ランタイムの命令を実行せずに記録する偽物。答えは引数を空白でつないだ文字列の先頭で引く。
type fakeEngine struct {
	calls   []string
	replies map[string]string
}

func (f *fakeEngine) Output(args ...string) (string, error) {
	line := strings.Join(args, " ")
	f.calls = append(f.calls, line)
	best, found := "", false
	for k := range f.replies {
		if strings.HasPrefix(line, k) && len(k) >= len(best) {
			best, found = k, true
		}
	}
	if !found {
		return "", errors.New("fake: no reply for " + line)
	}
	return f.replies[best], nil
}

func (f *fakeEngine) Run(args ...string) error {
	f.calls = append(f.calls, "RUN "+strings.Join(args, " "))
	return errors.New("fake: Run must not be called")
}

// world は、テストの中の外の世界。
type world struct {
	home     string
	env      map[string]string
	goos     string
	found    *runtime.Found // nil なら見つからない
	eng      *fakeEngine
	ollama   bool  // /api/version が Ollama
	llmErr   error // LLM に届かない
	gets     map[string]httpReply
	getURLs  []string
	isOURLs  []string
	insecure []bool   // IsOllama と Get に渡した insecure（呼んだ順）
	cas      []string // IsOllama と Get に渡した CA（呼んだ順）
}

type httpReply struct {
	status int
	body   string
}

var defs = fstest.MapFS{
	"proxy/Containerfile": {Data: []byte("FROM p")},
	"llm/Containerfile":   {Data: []byte("FROM l")},
	"agent/Containerfile": {Data: []byte("FROM a")},
}

// newWorld は、ふつうの Mac（podman machine が rootful で動いていて、Ollama にモデルがある）。
func newWorld(t *testing.T) *world {
	t.Helper()
	home := t.TempDir()
	return &world{
		home:  home,
		env:   map[string]string{},
		goos:  "darwin",
		found: &runtime.Found{Name: "podman", Path: "/opt/podman/bin/podman", Runtime: runtime.Podman{}},
		eng: &fakeEngine{replies: map[string]string{
			"--version":        "podman version 6.2.0\n",
			"version --format": "6.2.1\n",
			"machine inspect":  "running true\n",
		}},
		ollama: true,
		gets: map[string]httpReply{
			"http://localhost:11434/api/tags": {200, `{"models":[{"name":"qwen3-coder:30b"}]}`},
		},
	}
}

func (w *world) host() Host {
	return Host{
		Getenv: func(k string) string { return w.env[k] },
		Home:   w.home,
		GOOS:   w.goos,
		Find: func(name string) (runtime.Found, error) {
			if w.found == nil || (name != "" && name != w.found.Name) {
				return runtime.Found{}, runtime.ErrRuntimeNotFound
			}
			return *w.found, nil
		},
		Engine: func(runtime.Found) Engine { return w.eng },
		IsOllama: func(u string, tls launch.LLMTLS) (bool, error) {
			insecure := tls.InsecureSkipVerify
			w.isOURLs = append(w.isOURLs, u)
			w.insecure = append(w.insecure, insecure)
			w.cas = append(w.cas, string(tls.CA))
			if w.llmErr != nil {
				return false, w.llmErr
			}
			return w.ollama, nil
		},
		Get: func(u string, tls launch.LLMTLS) (int, []byte, error) {
			insecure := tls.InsecureSkipVerify
			w.getURLs = append(w.getURLs, u)
			w.insecure = append(w.insecure, insecure)
			w.cas = append(w.cas, string(tls.CA))
			if w.llmErr != nil {
				return 0, nil, w.llmErr
			}
			r, ok := w.gets[u]
			if !ok {
				return 404, nil, nil
			}
			return r.status, []byte(r.body), nil
		},
		Lstat: os.Lstat,
		Defs:  defs,
	}
}

// writeConfig は、~/.config/moatly/config.yaml を書く。
func (w *world) writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(w.home, ".config", "moatly", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// check は、id の結果を返す。
func check(t *testing.T, r Report, id string) Check {
	t.Helper()
	for _, c := range r.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("check %q がない: %+v", id, r.Checks)
	return Check{}
}

func TestRun_設定ファイルが無ければokでusing_defaults(t *testing.T) {
	w := newWorld(t)
	c := check(t, Run(w.host()), "config")
	if c.Status != OK || c.Detail != "~/.config/moatly/config.yaml (not found; using defaults)" {
		t.Errorf("config = %+v", c)
	}
}

func TestRun_設定ファイルを読めればokでパス(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "workdir: ro\n")
	c := check(t, Run(w.host()), "config")
	if c.Status != OK || c.Detail != "~/.config/moatly/config.yaml" {
		t.Errorf("config = %+v", c)
	}
}

func TestRun_設定ファイルの形が違えばfailでエラーの文(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "workdirr: ro\n")
	c := check(t, Run(w.host()), "config")
	if c.Status != Fail || !strings.Contains(c.Detail, "workdirr") || c.Fix == "" {
		t.Errorf("config = %+v", c)
	}
}

func TestRun_エージェントの定義の誤りは起動と同じ検証でfail(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "agent: doctor\n")
	c := check(t, Run(w.host()), "config")
	if c.Status != Fail || !strings.Contains(c.Detail, "reserved name") {
		t.Errorf("config = %+v", c)
	}
}

func TestRun_設定の失敗は人が直す(t *testing.T) {
	cases := map[string]func(w *world){
		"形の誤り":                func(w *world) { w.writeConfig(t, "workdirr: ro\n") },
		"エージェントの定義の誤り":        func(w *world) { w.writeConfig(t, "agent: doctor\n") },
		"知らないプロファイル":          func(w *world) { w.writeConfig(t, "profiles: [nope]\n") },
		"MOATLY_CONFIG が相対パス": func(w *world) { w.env["MOATLY_CONFIG"] = "rel/config.yaml" },
	}
	for name, setup := range cases {
		w := newWorld(t)
		setup(w)
		c := check(t, Run(w.host()), "config")
		if c.Status != Fail || !c.NeedsHuman {
			t.Errorf("%s: config = %+v, want fail で needs_human", name, c)
		}
	}
}

func TestRun_ランタイムが見つかれば版とパス(t *testing.T) {
	w := newWorld(t)
	c := check(t, Run(w.host()), "runtime")
	if c.Status != OK || c.Detail != "podman 6.2.0 (/opt/podman/bin/podman)" {
		t.Errorf("runtime = %+v", c)
	}
}

func TestRun_版が取れなければパスだけ(t *testing.T) {
	w := newWorld(t)
	delete(w.eng.replies, "--version")
	c := check(t, Run(w.host()), "runtime")
	if c.Status != OK || c.Detail != "/opt/podman/bin/podman" {
		t.Errorf("runtime = %+v", c)
	}
}

func TestRun_ランタイムが見つからなければfailでOSごとの入れ方(t *testing.T) {
	for goos, want := range map[string]string{"darwin": "brew install podman", "linux": "dnf install podman"} {
		w := newWorld(t)
		w.goos, w.found = goos, nil
		c := check(t, Run(w.host()), "runtime")
		if c.Status != Fail || !strings.Contains(c.Fix, want) || !c.NeedsHuman {
			t.Errorf("%s: runtime = %+v", goos, c)
		}
	}
}

func TestRun_machineが動いていてrootfulならok(t *testing.T) {
	w := newWorld(t)
	c := check(t, Run(w.host()), "machine")
	if c.Status != OK || c.Detail != "podman machine running (rootful)" {
		t.Errorf("machine = %+v", c)
	}
}

func TestRun_LinuxやDockerではmachineはskip(t *testing.T) {
	w := newWorld(t)
	w.goos = "linux"
	if c := check(t, Run(w.host()), "machine"); c.Status != Skip {
		t.Errorf("linux: machine = %+v", c)
	}
	w = newWorld(t)
	w.found = &runtime.Found{Name: "docker", Path: "/usr/local/bin/docker", Runtime: runtime.Docker{}}
	if c := check(t, Run(w.host()), "machine"); c.Status != Skip {
		t.Errorf("docker: machine = %+v", c)
	}
}

func TestRun_machineがrootlessならokに注記(t *testing.T) {
	w := newWorld(t)
	w.eng.replies["machine inspect"] = "running false\n"
	c := check(t, Run(w.host()), "machine")
	if c.Status != OK || c.Detail != "podman machine running (rootless; not the tested setup)" {
		t.Errorf("machine = %+v", c)
	}
}

func TestRun_machineが止まっていればfailでmachine_start(t *testing.T) {
	w := newWorld(t)
	w.eng.replies["machine inspect"] = "stopped true\n"
	c := check(t, Run(w.host()), "machine")
	if c.Status != Fail || c.Fix != "podman machine start" || !c.NeedsHuman {
		t.Errorf("machine = %+v", c)
	}
}

func TestRun_machineが無ければfailでinit_rootful(t *testing.T) {
	w := newWorld(t)
	delete(w.eng.replies, "machine inspect") // podman machine inspect は "VM does not exist" で失敗する
	c := check(t, Run(w.host()), "machine")
	if c.Status != Fail || !strings.Contains(c.Fix, "podman machine init --rootful") || !c.NeedsHuman {
		t.Errorf("machine = %+v", c)
	}
}

func TestRun_machineを見ないときはランタイムにつながらなければfail(t *testing.T) {
	w := newWorld(t)
	w.goos = "linux"
	delete(w.eng.replies, "version --format")
	c := check(t, Run(w.host()), "runtime")
	if c.Status != Fail || !strings.Contains(c.Detail, "podman 6.2.0") || !strings.Contains(c.Fix, "systemctl") || !c.NeedsHuman {
		t.Errorf("runtime = %+v", c)
	}
}

func TestRun_ランタイムのサーバーの版が下限より古ければfailで更新の案内(t *testing.T) {
	w := newWorld(t)
	w.goos = "linux"
	w.found = &runtime.Found{Name: "docker", Path: "/usr/bin/docker", Runtime: runtime.Docker{}}
	w.eng.replies["--version"] = "Docker version 29.0.0, build x\n" // CLI は新しくてもエンジンが古い
	w.eng.replies["version --format"] = "27.5.1\n"
	c := check(t, Run(w.host()), "runtime")
	if c.Status != Fail || !strings.Contains(c.Detail, "27.5.1") || !strings.Contains(c.Detail, "28.0") ||
		!strings.Contains(c.Fix, "update") || !c.NeedsHuman {
		t.Errorf("runtime = %+v", c)
	}
}

func TestRun_ランタイムにつながらなければ手元の命令の版で下限を見る(t *testing.T) {
	w := newWorld(t)
	w.eng.replies["--version"] = "podman version 5.6.2\n"
	w.eng.replies["machine inspect"] = "stopped true\n"
	delete(w.eng.replies, "version --format")
	c := check(t, Run(w.host()), "runtime")
	if c.Status != Fail || !strings.Contains(c.Detail, "5.6.2") || !strings.Contains(c.Fix, "Podman to 6.0") || !c.NeedsHuman {
		t.Errorf("runtime = %+v", c)
	}
}

func TestRun_LLMがOllamaならok(t *testing.T) {
	w := newWorld(t)
	c := check(t, Run(w.host()), "llm")
	if c.Status != OK || c.Detail != "http://localhost:11434 (Ollama)" {
		t.Errorf("llm = %+v", c)
	}
	if len(w.isOURLs) != 1 || w.isOURLs[0] != "http://localhost:11434" {
		t.Errorf("IsOllama に渡した URL = %v", w.isOURLs)
	}
}

func TestRun_LLMがOllamaでなく届けばOpenAI互換でok(t *testing.T) {
	w := newWorld(t)
	w.ollama = false
	w.writeConfig(t, "llm:\n  url: http://localhost:8080/v1\n")
	c := check(t, Run(w.host()), "llm")
	if c.Status != OK || c.Detail != "http://localhost:8080/v1 (OpenAI-compatible)" {
		t.Errorf("llm = %+v", c)
	}
}

func TestRun_LLMに届かなければfailでOllamaを起動する案内(t *testing.T) {
	w := newWorld(t)
	w.llmErr = errors.New("connection refused")
	c := check(t, Run(w.host()), "llm")
	if c.Status != Fail || !strings.Contains(c.Detail, "cannot reach") || !strings.Contains(c.Fix, "Ollama") || !c.NeedsHuman {
		t.Errorf("llm = %+v", c)
	}
}

func TestRun_外のLLMでremote_approvedが合わなければfailで問い合わせない(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "llm:\n  url: https://llm.example.com/v1\n")
	r := Run(w.host())
	c := check(t, r, "llm")
	if c.Status != Fail || !strings.Contains(c.Fix, "remote_approved: https://llm.example.com/v1") || !c.NeedsHuman {
		t.Errorf("llm = %+v", c)
	}
	if len(w.isOURLs) != 0 || len(w.getURLs) != 0 {
		t.Errorf("承認されていない宛先に問い合わせた: %v %v", w.isOURLs, w.getURLs)
	}
	if c := check(t, r, "config"); c.Status != OK {
		t.Errorf("承認は llm の項目で見る: config = %+v", c)
	}
}

func TestRun_insecure_skip_verifyなら問い合わせも証明書を確かめず書かなければ確かめる(t *testing.T) {
	w := newWorld(t)
	w.ollama = false
	w.writeConfig(t, "llm:\n  url: https://llm.example.com/v1\n  remote_approved: https://llm.example.com/v1\n  insecure_skip_verify: true\n")
	Run(w.host())
	if len(w.insecure) != 2 || !w.insecure[0] || !w.insecure[1] {
		t.Errorf("IsOllama・Get に渡した insecure = %v, want [true true]", w.insecure)
	}
	w = newWorld(t)
	w.ollama = false
	w.writeConfig(t, "llm:\n  url: https://llm.example.com/v1\n  remote_approved: https://llm.example.com/v1\n")
	Run(w.host())
	if len(w.insecure) != 2 || w.insecure[0] || w.insecure[1] {
		t.Errorf("書かなければ insecure = %v, want [false false]", w.insecure)
	}
}

func TestRun_insecure_skip_verifyならllmはokのまま詳細に警告とAIエージェントが書かない行であることを出す(t *testing.T) {
	w := newWorld(t)
	w.ollama = false
	w.writeConfig(t, "llm:\n  url: https://llm.example.com/v1\n  remote_approved: https://llm.example.com/v1\n  insecure_skip_verify: true\n")
	r := Run(w.host())
	c := check(t, r, "llm")
	for _, want := range []string{"⚠", "TLS certificate not verified", "llm.insecure_skip_verify", "an AI agent must not write this line"} {
		if c.Status != OK || !strings.Contains(c.Detail, want) {
			t.Errorf("llm = %+v, want ok で詳細に %q", c, want)
		}
	}
}

func TestRun_OllamaにモデルがあればOK(t *testing.T) {
	w := newWorld(t)
	c := check(t, Run(w.host()), "model")
	if c.Status != OK || c.Detail != "qwen3-coder:30b" {
		t.Errorf("model = %+v", c)
	}
}

func TestRun_Ollamaにモデルが無ければfailでollama_pull(t *testing.T) {
	w := newWorld(t)
	w.gets["http://localhost:11434/api/tags"] = httpReply{200, `{"models":[{"name":"llama3:latest"}]}`}
	c := check(t, Run(w.host()), "model")
	if c.Status != Fail || c.Detail != "qwen3-coder:30b is not in Ollama" || c.Fix != "ollama pull qwen3-coder:30b" ||
		c.Note != "large download" || !c.NeedsHuman {
		t.Errorf("model = %+v", c)
	}
}

func TestRun_LLMに届かなければmodelはskip(t *testing.T) {
	w := newWorld(t)
	w.llmErr = errors.New("connection refused")
	if c := check(t, Run(w.host()), "model"); c.Status != Skip {
		t.Errorf("model = %+v", c)
	}
}

func TestRun_タグを省いたモデル名はlatestとみなす(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "llm:\n  model: llama3\n")
	w.gets["http://localhost:11434/api/tags"] = httpReply{200, `{"models":[{"name":"llama3:latest"}]}`}
	if c := check(t, Run(w.host()), "model"); c.Status != OK {
		t.Errorf("model = %+v", c)
	}
}

func TestRun_OpenAI互換ならv1_modelsにあるか(t *testing.T) {
	w := newWorld(t)
	w.ollama = false
	w.writeConfig(t, "llm:\n  url: http://localhost:8080/v1\n  model: m1\n")
	w.gets["http://localhost:8080/v1/models"] = httpReply{200, `{"data":[{"id":"m0"},{"id":"m1"}]}`}
	if c := check(t, Run(w.host()), "model"); c.Status != OK || c.Detail != "m1" {
		t.Errorf("model = %+v", c)
	}
	w.gets["http://localhost:8080/v1/models"] = httpReply{200, `{"data":[{"id":"m0"}]}`}
	if c := check(t, Run(w.host()), "model"); c.Status != Fail || !strings.Contains(c.Fix, "llm.model") || !strings.Contains(c.Fix, "m0") || !c.NeedsHuman {
		t.Errorf("model = %+v", c)
	}
}

func TestRun_モデルの一覧を取れなければskipで理由を出す(t *testing.T) {
	w := newWorld(t)
	w.ollama = false
	w.writeConfig(t, "llm:\n  url: http://localhost:8080/v1\n")
	w.gets["http://localhost:8080/v1/models"] = httpReply{500, `{"error":"boom"}`}
	c := check(t, Run(w.host()), "model")
	want := "cannot list the models of the LLM (http://localhost:8080/v1/models returned 500)"
	if c.Status != Skip || c.Detail != want {
		t.Errorf("model = %+v, want detail %q", c, want)
	}
}

func TestRun_モデルの一覧に401か403が返ればキーが要るのでllm_modelを自分で確かめるよう出す(t *testing.T) {
	for _, code := range []int{401, 403} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			w := newWorld(t)
			w.ollama = false
			w.writeConfig(t, "llm:\n  url: http://localhost:8080/v1\n")
			w.gets["http://localhost:8080/v1/models"] = httpReply{code, `{"error":"no key"}`}
			c := check(t, Run(w.host()), "model")
			want := "cannot check: the LLM needs the API key to list its models, and moatly doctor does not use the key. Check llm.model yourself."
			if c.Status != Skip || c.Detail != want || c.Fix != "" || c.NeedsHuman {
				t.Errorf("model = %+v, want skip with detail %q, no fix", c, want)
			}
		})
	}
}

// writeKey は、API キーのファイルを mode で置く（中身はダミー）。
func (w *world) writeKey(t *testing.T, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(w.home, ".local", "share", "moatly", "llm", "key")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("dummy"), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRun_ローカルのOllamaでキーが無ければnot_needed(t *testing.T) {
	w := newWorld(t)
	c := check(t, Run(w.host()), "api_key")
	if c.Status != Skip || c.Detail != "not needed (local Ollama)" {
		t.Errorf("api_key = %+v", c)
	}
}

func TestRun_キーが要る形でファイルが無ければnot_set(t *testing.T) {
	w := newWorld(t)
	w.ollama = false
	w.writeConfig(t, "llm:\n  url: http://localhost:8080/v1\n")
	c := check(t, Run(w.host()), "api_key")
	if c.Status != Skip || c.Detail != "not set (needed only if your LLM requires a key)" {
		t.Errorf("api_key = %+v", c)
	}
	if c.Fix != "moatly login llm" || !c.NeedsHuman {
		t.Errorf("api_key = %+v, want fix moatly login llm（needs_human）", c)
	}
}

func TestRun_キーのファイルが0600ならok(t *testing.T) {
	w := newWorld(t)
	w.writeKey(t, 0o600)
	c := check(t, Run(w.host()), "api_key")
	if c.Status != OK || c.Detail != "~/.local/share/moatly/llm/key (mode 0600)" {
		t.Errorf("api_key = %+v", c)
	}
}

func TestRun_キーのファイルの権限が広ければfailでchmodかmoatly_login_llmの案内(t *testing.T) {
	w := newWorld(t)
	p := w.writeKey(t, 0o644)
	c := check(t, Run(w.host()), "api_key")
	if c.Status != Fail || c.Fix != "chmod 600 "+p+", or save it again with moatly login llm" || !c.NeedsHuman {
		t.Errorf("api_key = %+v", c)
	}
}

func TestRun_キーのフォルダがリンクならfail(t *testing.T) {
	w := newWorld(t)
	real := filepath.Join(w.home, "elsewhere")
	data := filepath.Join(w.home, ".local", "share", "moatly")
	for _, d := range []string{real, data} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(real, "key"), []byte("dummy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(data, "llm")); err != nil {
		t.Fatal(err)
	}
	c := check(t, Run(w.host()), "api_key")
	if c.Status != Fail || !strings.Contains(c.Detail, "symbolic link") || !c.NeedsHuman {
		t.Errorf("api_key = %+v", c)
	}
}

func TestRun_キーのファイルがリンクならfail(t *testing.T) {
	w := newWorld(t)
	p := w.writeKey(t, 0o600)
	real := p + ".real"
	if err := os.Rename(p, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, p); err != nil {
		t.Fatal(err)
	}
	c := check(t, Run(w.host()), "api_key")
	if c.Status != Fail || !strings.Contains(c.Detail, "regular file") || !c.NeedsHuman {
		t.Errorf("api_key = %+v", c)
	}
}

func TestRun_有効なプロファイルが無ければnone_enabled(t *testing.T) {
	w := newWorld(t)
	c := check(t, Run(w.host()), "profiles")
	if c.Status != Skip || c.Detail != "none enabled" {
		t.Errorf("profiles = %+v", c)
	}
}

func TestRun_有効なプロファイルの名前と宛先とツールの数(t *testing.T) {
	w := newWorld(t)
	cfg := w.writeConfig(t, "profiles: [docs]\n")
	data, err := os.ReadFile("../../examples/profiles/docs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(cfg), "profiles")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs.yaml"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	c := check(t, Run(w.host()), "profiles")
	if c.Status != OK || c.Detail != "docs (2 destinations, 1 tool)" {
		t.Errorf("profiles = %+v", c)
	}
}

// buildImages は、3 つのイメージが今の定義で作られている状態にする。
func (w *world) buildImages(t *testing.T) {
	t.Helper()
	for _, img := range []struct{ tag, dir string }{{launch.ProxyImage, "proxy"}, {launch.RelayImage, "llm"}, {launch.AgentImage, "agent"}} {
		h, err := launch.DefinitionHash(defs, img.dir)
		if err != nil {
			t.Fatal(err)
		}
		w.eng.replies[strings.Join(runtime.Podman{}.ImageLabelArgs(img.tag, launch.HashLabel), " ")] = h + "\n"
	}
}

func TestRun_イメージが今の定義で作られていればok(t *testing.T) {
	w := newWorld(t)
	w.buildImages(t)
	c := check(t, Run(w.host()), "images")
	if c.Status != OK || c.Detail != "up to date" {
		t.Errorf("images = %+v", c)
	}
}

func TestRun_イメージが無ければnot_built_yetで古ければout_of_date(t *testing.T) {
	w := newWorld(t)
	c := check(t, Run(w.host()), "images")
	if c.Status != Skip || c.Detail != "not built yet (built on the first run; needs the internet)" {
		t.Errorf("images = %+v", c)
	}
	w.buildImages(t)
	w.eng.replies[strings.Join(runtime.Podman{}.ImageLabelArgs(launch.RelayImage, launch.HashLabel), " ")] = "old\n"
	c = check(t, Run(w.host()), "images")
	if c.Status != Skip || c.Detail != "out of date (rebuilt on the next run; needs the internet)" {
		t.Errorf("images = %+v", c)
	}
}

func TestRun_ランタイムにつながらなければimagesはskip(t *testing.T) {
	w := newWorld(t)
	w.buildImages(t)
	w.eng.replies["machine inspect"] = "stopped true\n"
	delete(w.eng.replies, "version --format")
	c := check(t, Run(w.host()), "images")
	if c.Status != Skip || !strings.Contains(c.Detail, "cannot check") {
		t.Errorf("images = %+v", c)
	}
}

func TestRun_設定に問題があればprofilesとimagesはskip(t *testing.T) {
	w := newWorld(t)
	w.buildImages(t)
	w.writeConfig(t, "profiles: [nosuch]\n")
	r := Run(w.host())
	for _, id := range []string{"profiles", "images"} {
		if c := check(t, r, id); c.Status != Skip || !strings.Contains(c.Detail, "config") {
			t.Errorf("%s = %+v", id, c)
		}
	}
}

func TestReport_failの数がProblemsでfailがなければOK(t *testing.T) {
	w := newWorld(t)
	w.buildImages(t)
	r := Run(w.host())
	if r.Problems() != 0 || !r.OK() {
		t.Errorf("Problems = %d, OK = %v: %+v", r.Problems(), r.OK(), r.Checks)
	}
	w.llmErr = errors.New("refused")
	w.found = nil
	r = Run(w.host())
	if r.Problems() != 2 || r.OK() {
		t.Errorf("Problems = %d, OK = %v: %+v", r.Problems(), r.OK(), r.Checks)
	}
}

func TestRun_ランタイムには読むだけの命令しか送らない(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "profiles: [p]\n")
	dir := filepath.Join(w.home, ".config", "moatly", "profiles")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "p.yaml"), []byte("packages: [jq]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	Run(w.host())
	readOnly := []string{"--version", "version ", "machine inspect ", "image inspect "}
	for _, call := range w.eng.calls {
		allowed := false
		for _, p := range readOnly {
			allowed = allowed || strings.HasPrefix(call, p)
		}
		if !allowed {
			t.Errorf("読むだけでない命令を送った: %q", call)
		}
	}
	if len(w.eng.calls) == 0 {
		t.Error("ランタイムに何も問い合わせていない")
	}
}

func TestRun_10個を決まった順で返す(t *testing.T) {
	var ids []string
	for _, c := range Run(newWorld(t).host()).Checks {
		ids = append(ids, c.ID)
	}
	want := "config runtime machine llm model api_key profiles mcp otel images"
	if strings.Join(ids, " ") != want {
		t.Errorf("ids = %v, want %s", ids, want)
	}
}

func TestRun_llmのURLの形が違えばconfigだけfailで二重に数えない(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "llm:\n  url: ftp://x\n")
	r := Run(w.host())
	if c := check(t, r, "config"); c.Status != Fail {
		t.Errorf("config = %+v", c)
	}
	if c := check(t, r, "llm"); c.Status != Skip {
		t.Errorf("llm = %+v", c)
	}
}

func TestRun_使うMCPが無ければmcpはskip(t *testing.T) {
	if c := check(t, Run(newWorld(t).host()), "mcp"); c.Status != Skip || c.Detail != "none" {
		t.Errorf("mcp = %+v", c)
	}
}

// writeMCPToken は、url のトークンのファイルを mode で置く。
func (w *world) writeMCPToken(t *testing.T, url string, mode os.FileMode) string {
	t.Helper()
	p := launch.MCPTokenPath(filepath.Join(w.home, ".local", "share", "moatly"), url)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("secret-token"), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRun_mcpは使うMCPの名前とトークンの有無を出す(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "mcp:\n  docs:\n    url: https://mcp.example/mcp\n  local:\n    url: http://localhost:11997/mcp\n")
	w.writeMCPToken(t, "https://mcp.example/mcp", 0o600)
	c := check(t, Run(w.host()), "mcp")
	if c.Status != OK || c.Detail != "docs (token), local (no token)" {
		t.Errorf("mcp = %+v", c)
	}
}

func TestRun_MCPのトークンの権限が広ければmcpはfail(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "mcp:\n  docs:\n    url: https://mcp.example/mcp\n")
	p := w.writeMCPToken(t, "https://mcp.example/mcp", 0o644)
	c := check(t, Run(w.host()), "mcp")
	if c.Status != Fail || !strings.Contains(c.Detail, "docs") || c.Fix != "chmod 600 "+p+", or save it again with moatly mcp login docs --token" || !c.NeedsHuman {
		t.Errorf("mcp = %+v", c)
	}
}

func TestRun_設定に問題があればmcpはskip(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "profiles: [nosuch]\n")
	if c := check(t, Run(w.host()), "mcp"); c.Status != Skip || !strings.Contains(c.Detail, "config") {
		t.Errorf("mcp = %+v", c)
	}
}

// signIn は、url にサインイン済みの状態（期限 expires）を置く（moatly mcp login と同じ場所）。renewable ならリフレッシュトークンあり。
func (w *world) signIn(t *testing.T, url string, expires time.Time, renewable bool) mcpauth.Store {
	t.Helper()
	s := launch.MCPOAuthStore(filepath.Join(w.home, ".local", "share", "moatly"), url)
	st := mcpauth.State{URL: url, IssuedAt: expires.Add(-time.Hour), ExpiresAt: expires}
	if renewable {
		st.RefreshToken = "rt"
	}
	if err := s.Save(st); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAccessToken("at"); err != nil {
		t.Fatal(err)
	}
	return s
}

var doctorNow = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func TestRun_mcpはサインイン済みならoauthと期限の目安を出す(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "mcp:\n  docs:\n    url: https://mcp.example/mcp\n")
	w.signIn(t, "https://mcp.example/mcp", doctorNow.Add(42*time.Minute), true)
	h := w.host()
	h.Now = func() time.Time { return doctorNow }
	c := check(t, Run(h), "mcp")
	if c.Status != OK || c.Detail != "docs (oauth, access token expires in 42m)" {
		t.Errorf("mcp = %+v", c)
	}
}

func TestRun_サインインの状態のファイルの権限が広ければmcpはfail(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "mcp:\n  docs:\n    url: https://mcp.example/mcp\n")
	s := w.signIn(t, "https://mcp.example/mcp", doctorNow.Add(time.Hour), true)
	os.Chmod(s.StateFile(), 0o644)
	c := check(t, Run(w.host()), "mcp")
	if c.Status != Fail || c.Fix != "chmod 600 "+s.StateFile()+", or sign in again with moatly mcp login docs" || !c.NeedsHuman {
		t.Errorf("mcp = %+v", c)
	}
}

func TestRun_サインインの期限が切れ更新できなければmcpはfail(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "mcp:\n  docs:\n    url: https://mcp.example/mcp\n")
	w.signIn(t, "https://mcp.example/mcp", doctorNow.Add(-time.Minute), false)
	h := w.host()
	h.Now = func() time.Time { return doctorNow }
	c := check(t, Run(h), "mcp")
	if c.Status != Fail || !strings.Contains(c.Detail, "sign-in expired") || c.Fix != "a person signs in again: moatly mcp login docs" || !c.NeedsHuman {
		t.Errorf("mcp = %+v", c)
	}
}

// caPEM は、テストのための自己署名の CA の証明書（PEM）。
func caPEM(t *testing.T) []byte {
	t.Helper()
	srv := httptest.NewTLSServer(nil)
	defer srv.Close()
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
}

const caConfig = "llm:\n  url: https://llm.example.com/v1\n  remote_approved: https://llm.example.com/v1\n  ca_file: corp-ca.pem\n"

func TestRun_ca_fileなら問い合わせも同じCAを足して確かめllmの詳細にCAを足していることを出す(t *testing.T) {
	w := newWorld(t)
	w.ollama = false
	cfg := w.writeConfig(t, caConfig)
	ca := caPEM(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(cfg), "corp-ca.pem"), ca, 0o644); err != nil {
		t.Fatal(err)
	}
	r := Run(w.host())
	if len(w.cas) != 2 || w.cas[0] != string(ca) || w.cas[1] != string(ca) {
		t.Errorf("IsOllama・Get に渡した CA が、ファイルの中身でない: %q", w.cas)
	}
	c := check(t, r, "llm")
	want := "https://llm.example.com/v1 (OpenAI-compatible; also trusting the CA certificates in ~/.config/moatly/corp-ca.pem, llm.ca_file)"
	if c.Status != OK || c.Detail != want {
		t.Errorf("llm = %+v, want ok %q", c, want)
	}
}

func TestRun_ca_fileのファイルが使えなければllmはfailでLLMには問い合わせない(t *testing.T) {
	for name, put := range map[string]func(t *testing.T, p string){
		"無い": func(t *testing.T, p string) {},
		"証明書が無い": func(t *testing.T, p string) {
			if err := os.WriteFile(p, []byte("not a certificate\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"シンボリックリンク": func(t *testing.T, p string) {
			real := filepath.Join(t.TempDir(), "real.pem")
			if err := os.WriteFile(real, caPEM(t), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, p); err != nil {
				t.Fatal(err)
			}
		},
	} {
		w := newWorld(t)
		w.ollama = false
		cfg := w.writeConfig(t, caConfig)
		put(t, filepath.Join(filepath.Dir(cfg), "corp-ca.pem"))
		r := Run(w.host())
		c := check(t, r, "llm")
		if c.Status != Fail || !c.NeedsHuman || !strings.Contains(c.Detail, "llm.ca_file") || !strings.Contains(c.Fix, "a person") || !strings.Contains(c.Fix, "llm.ca_file") {
			t.Errorf("%s: llm = %+v, want fail（needs_human）で llm.ca_file を人が直す案内", name, c)
		}
		if !strings.Contains(c.Note, "an AI agent must not") {
			t.Errorf("%s: Note = %q, want AI エージェントが書かない行であること", name, c.Note)
		}
		if len(w.isOURLs) != 0 || len(w.getURLs) != 0 {
			t.Errorf("%s: 確かめ方が決まらないのに LLM に問い合わせた: %v %v", name, w.isOURLs, w.getURLs)
		}
	}
}

func TestRun_otelが無ければotelはskip(t *testing.T) {
	if c := check(t, Run(newWorld(t).host()), "otel"); c.Status != Skip || c.Detail != "off" {
		t.Errorf("otel = %+v", c)
	}
}

// writeOTelAuth は、OpenTelemetry の認証のファイルを mode で置く。
func (w *world) writeOTelAuth(t *testing.T, mode os.FileMode) string {
	t.Helper()
	p := launch.OTelAuthPath(filepath.Join(w.home, ".local", "share", "moatly"))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("Basic c2VjcmV0"), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRun_otelは送り先と信号と認証の有無を出す(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "otel:\n  endpoint: http://localhost:3000/api/public/otel\n  signals: [traces, logs]\n")
	if c := check(t, Run(w.host()), "otel"); c.Status != OK || c.Detail != "http://localhost:3000/api/public/otel (this machine; traces, logs; no credentials)" {
		t.Errorf("otel = %+v", c)
	}
	w.writeConfig(t, "otel:\n  endpoint: https://otel.example/api/otel\n")
	w.writeOTelAuth(t, 0o600)
	if c := check(t, Run(w.host()), "otel"); c.Status != OK || c.Detail != "https://otel.example/api/otel (outside this machine; traces; credentials set)" {
		t.Errorf("otel = %+v", c)
	}
}

func TestRun_OpenTelemetryの認証の権限が広ければotelはfail(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "otel:\n  endpoint: http://localhost:4318\n")
	p := w.writeOTelAuth(t, 0o644)
	c := check(t, Run(w.host()), "otel")
	if c.Status != Fail || c.Fix != "chmod 600 "+p+", or save them again with moatly login otel" || !c.NeedsHuman {
		t.Errorf("otel = %+v", c)
	}
}

func TestRun_設定に問題があればotelはskip(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "profiles: [nosuch]\notel:\n  endpoint: http://localhost:4318\n")
	if c := check(t, Run(w.host()), "otel"); c.Status != Skip || !strings.Contains(c.Detail, "config") {
		t.Errorf("otel = %+v", c)
	}
}
