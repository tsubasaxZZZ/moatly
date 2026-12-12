//go:build integration

package integration

// 結合テストの土台: moatly と偽物の LLM（echo-llm）をビルドし、コンテナランタイムを決める。
// MOATLY_RUNTIME=docker なら docker、それ以外（空・podman）なら podman。moatly 本体も同じ変数を見る。
// 一時の設定（MOATLY_CONFIG）と置き場所（XDG_DATA_HOME）を使い、利用者の本物の設定には触れない。
// テストは順に流す（net → agent → workdir → mcp → oauth → tls → otel）。どれも同じ組み合わせ（プロファイルなし）の proxy などを使うので、並べて流さない。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

var (
	repoRoot string // リポジトリの根
	binDir   string // moatly と echo-llm を置く（PATH の先頭に足す）
	tmpRoot  string // テストの一時のフォルダの親（シンボリックリンクを解いたもの）
	rt       *runtimeInfo
)

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	wd, err := os.Getwd()
	if err != nil {
		fmt.Println(err)
		return 2
	}
	repoRoot = filepath.Clean(filepath.Join(wd, "..", ".."))
	d, err := os.MkdirTemp("", "moatly-it-")
	if err != nil {
		fmt.Println(err)
		return 2
	}
	// Mac の /var は /private/var へのリンク。作業フォルダの比べ方（履歴の名前・置き場所との重なり）を本物に合わせる
	if tmpRoot, err = filepath.EvalSymlinks(d); err != nil {
		fmt.Println(err)
		return 2
	}
	binDir = filepath.Join(tmpRoot, "bin")
	if rt, err = detectRuntime(); err != nil {
		fmt.Println(err)
		return 2
	}
	defer rt.rmTmp(tmpRoot)
	for _, b := range [][2]string{{"moatly", "./cmd/moatly"}, {"echo-llm", "./tests/echo-llm"}, {"echo-mcp", "./tests/echo-mcp"}, {"echo-otel", "./tests/echo-otel"}} {
		c := exec.Command("go", "build", "-o", filepath.Join(binDir, b[0]), b[1])
		c.Dir = repoRoot
		if out, err := c.CombinedOutput(); err != nil {
			fmt.Printf("go build %s: %v\n%s", b[1], err, out)
			return 2
		}
	}
	os.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	fmt.Printf("(runtime: %s %s)\n", rt.name, rt.version())
	fmt.Printf("(LLM model: %s; MOATLY_TEST_LLM_MODEL to change it)\n", llmModel)
	return m.Run()
}

// llmModel は、このマシンの LLM（127.0.0.1:11434）で起動するときのモデル。
// 初期値は moatly の初期値と同じ。手元の Ollama に無ければ、MOATLY_TEST_LLM_MODEL で手元にあるモデルを指す
// （例: MOATLY_TEST_LLM_MODEL=deepseek-r1:8b make test-workdir）。CI の偽物の Ollama（tests/fake-ollama.conf）は初期値に答える。
var llmModel = testLLMModel()

func testLLMModel() string {
	if m := os.Getenv("MOATLY_TEST_LLM_MODEL"); m != "" {
		return m
	}
	return "qwen3-coder:30b"
}

// runtimeInfo はコンテナランタイムとその性質。
type runtimeInfo struct {
	name          string // podman か docker
	host          string // コンテナから見たホストの名前（host.containers.internal・host.docker.internal）
	localRootless bool   // このマシンで動く rootless の Podman（Linux）。Mac の Podman machine はリモートで rootful
	macRootful    bool   // Mac の rootful な Podman machine（リモートで rootful）
	dataHome      string // 本物の XDG_DATA_HOME（rootless Podman の置き場所の親）
}

func detectRuntime() (*runtimeInfo, error) {
	r := &runtimeInfo{name: os.Getenv("MOATLY_RUNTIME")}
	home, _ := os.UserHomeDir()
	extra := ""
	switch r.name {
	case "", "podman":
		r.name, r.host, extra = "podman", "host.containers.internal", "/opt/podman/bin"
	case "docker":
		r.host = "host.docker.internal"
		extra = filepath.Join(home, ".docker/bin") + string(os.PathListSeparator) + "/Applications/Docker.app/Contents/Resources/bin"
	default:
		return nil, fmt.Errorf("MOATLY_RUNTIME=%s は結合テストでは使えません（podman か docker）", r.name)
	}
	// PATH になければ、moatly と同じ場所を探す（Podman は /opt/podman/bin、Docker Desktop は ~/.docker/bin とアプリの中）
	if _, err := exec.LookPath(r.name); err != nil {
		os.Setenv("PATH", extra+string(os.PathListSeparator)+os.Getenv("PATH"))
		if _, err := exec.LookPath(r.name); err != nil {
			return nil, fmt.Errorf("%s が見つかりません", r.name)
		}
	}
	r.dataHome = os.Getenv("XDG_DATA_HOME")
	if r.dataHome == "" {
		r.dataHome = filepath.Join(home, ".local", "share")
	}
	if r.name == "podman" {
		info, _ := r.out("info", "--format", "{{.Host.Security.Rootless}} {{.Host.ServiceIsRemote}}")
		r.localRootless = info == "true false"
		r.macRootful = info == "false true"
	}
	return r, nil
}

func (r *runtimeInfo) version() string {
	v, _ := r.out("version", "--format", "{{.Server.Version}}")
	return v
}

// out はランタイムを動かし、標準出力の前後の空白を除いて返す。
func (r *runtimeInfo) out(args ...string) (string, error) {
	b, err := exec.Command(r.name, args...).Output()
	return strings.TrimSpace(string(b)), err
}

func (r *runtimeInfo) ok(args ...string) bool { return exec.Command(r.name, args...).Run() == nil }

func (r *runtimeInfo) exists(c string) bool    { return r.ok("container", "inspect", c) }
func (r *runtimeInfo) netExists(n string) bool { return r.ok("network", "inspect", n) }
func (r *runtimeInfo) volExists(v string) bool { return r.ok("volume", "inspect", v) }

// names は（止まったものも含めた）コンテナの名前。
func (r *runtimeInfo) names() []string {
	o, _ := r.out("ps", "-a", "--format", "{{.Names}}")
	return strings.Fields(o)
}

// anyName は prefix で始まる名前のコンテナがあるか。
func (r *runtimeInfo) anyName(prefix string) bool {
	for _, n := range r.names() {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
}

// runningOn はネットワーク net につながって動いているエージェント（moatly-agent-*）があるか。
func (r *runtimeInfo) runningOn(net string) bool {
	o, _ := r.out("ps", "-q", "--filter", "name=moatly-agent-", "--filter", "network="+net)
	return o != ""
}

// agentOn はネットワーク net につながって動いているエージェントの名前（1 つ目）。
func (r *runtimeInfo) agentOn(net string) string {
	o, _ := r.out("ps", "--filter", "name=moatly-agent-", "--filter", "network="+net, "--format", "{{.Names}}")
	f := strings.Fields(o)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// gateway はネットワークのゲートウェイの IP。
func (r *runtimeInfo) gateway(net string) string {
	f := "{{range .Subnets}}{{.Gateway}}{{end}}"
	if r.name == "docker" {
		f = "{{range .IPAM.Config}}{{.Gateway}}{{end}}"
	}
	o, _ := r.out("network", "inspect", net, "--format", f)
	return o
}

func (r *runtimeInfo) id(c string) string {
	o, _ := r.out("inspect", "-f", "{{.Id}}", c)
	return o
}

// netsOf はコンテナがつながるネットワークの名前。
func (r *runtimeInfo) netsOf(c string) []string {
	o, _ := r.out("inspect", "-f", "{{range $k, $v := .NetworkSettings.Networks}}{{$k}} {{end}}", c)
	return strings.Fields(o)
}

// keepStorage: テストは XDG_DATA_HOME を一時のフォルダに変える。Linux の rootless Podman はイメージ・コンテナ・ネットワークを
// $XDG_DATA_HOME/containers に置くので、そのままでは置き場所まで一時に移る（イメージの作り直し、ほかのコンテナが見えない）。
// その下の containers を、本物の置き場所へのリンクにする（消すときは RemoveAll がリンクだけを消す）。
// Mac の Podman machine・Docker では何もしない（置き場所はホストの XDG_DATA_HOME の下にない）。
func (r *runtimeInfo) keepStorage(dataHome string) error {
	if !r.localRootless {
		return nil
	}
	real := filepath.Join(r.dataHome, "containers")
	if _, err := os.Stat(real); err != nil {
		return nil
	}
	if err := os.MkdirAll(dataHome, 0o755); err != nil {
		return err
	}
	return os.Symlink(real, filepath.Join(dataHome, "containers"))
}

// rmTmp は一時のフォルダを消す。rootless Podman では、コンテナの中の利用者が作ったファイルが
// ホストの別の uid（subuid）の持ち物になり消せないので、podman unshare の中で消し直す。
func (r *runtimeInfo) rmTmp(dir string) {
	if os.RemoveAll(dir) == nil || r.name != "podman" {
		return
	}
	// podman は本物の置き場所で動かす
	c := exec.Command("podman", "unshare", "rm", "-rf", dir)
	c.Env = append(os.Environ(), "XDG_DATA_HOME="+r.dataHome)
	_ = c.Run()
}

// 名前のハッシュ（moatly と同じ式。式を変えたら internal/launch と合わせる）。

func sha12(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:12]
}

// relayHash: このマシンの Ollama の形（llm.url は http://localhost:<port>/v1）の中継のハッシュ
// （mode・上流・Host ヘッダー・prefix・model を改行でつないだものの SHA-256 の頭 12 桁。launch.Relay.Hash と同じ）
func relayHash(port, model string) string {
	return sha12(fmt.Sprintf("ollama\nhttp://%s:%s\nlocalhost:%s\n/v1\n%s", rt.host, port, port, model))
}

// setHash: 組み合わせのハッシュ（宛先を小文字で並べ改行でつないだ行と relay=<中継のハッシュ> の行をつないだもの。launch.SetHash と同じ）
func setHash(dests, relay string) string {
	if dests == "" {
		return sha12("relay=" + relay)
	}
	return sha12(dests + "\nrelay=" + relay)
}

// setHashMCP: 外の MCP のある組み合わせのハッシュ（setHash の行のあとに、並べた mcp=<MCP の URL のハッシュ> の行。launch.SetHash と同じ）
func setHashMCP(dests, relay string, mcp ...string) string {
	sort.Strings(mcp)
	lines := "relay=" + relay
	if dests != "" {
		lines = dests + "\n" + lines
	}
	for _, m := range mcp {
		lines += "\nmcp=" + m
	}
	return sha12(lines)
}

// otelHash: OpenTelemetry の中継のハッシュ（URL・signals=<カンマでつないだもの>・名前の順の header=<名前>:<値> の行。
// launch.OTelRelay.Hash と同じ）。headers は「名前:値」の形で、名前の順に渡す
func otelHash(url, signals string, headers ...string) string {
	lines := url + "\nsignals=" + signals
	for _, h := range headers {
		lines += "\nheader=" + h
	}
	return sha12(lines)
}

// setHashOTel: OpenTelemetry の中継のある組み合わせのハッシュ（setHash の行のあとに otel=<中継のハッシュ> の行。launch.SetHashOTel と同じ）
func setHashOTel(dests, relay, otel string) string {
	lines := "relay=" + relay
	if dests != "" {
		lines = dests + "\n" + lines
	}
	return sha12(lines + "\notel=" + otel)
}

// waitFor は cond が真になるまで、間隔 interval で最大 limit だけ待つ。
func waitFor(limit, interval time.Duration, cond func() bool) bool {
	end := time.Now().Add(limit)
	for {
		if cond() {
			return true
		}
		if time.Now().After(end) {
			return false
		}
		time.Sleep(interval)
	}
}
