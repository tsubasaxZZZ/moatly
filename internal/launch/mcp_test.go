package launch

// テストリスト（外の MCP の中継。種類 mcp の service: 前 moatly-svc-<hash>・後ろ moatly-svcup-<hash>・ソケット moatly-svcsock-<hash>）
//   [x] 外の MCP の宛先はそのまま。Host ヘッダーは、ポートが初期値ならホスト名だけ。パスは SVC_PATH
//   [x] このマシン（localhost）の MCP は、ランタイムのホストへの名前に置き換え、Host ヘッダーは localhost:<port>
//   [x] 後ろの中継の環境変数は LLM_ROLE=service・SVC_KIND=mcp・SVC_NAME・SVC_UPSTREAM・SVC_HOST_HEADER・SVC_PATH
//   [x] トークンのフォルダの名前は URL のハッシュ（MCPHash。前の版と同じ場所）
//   → 中継のハッシュ・名前・組み合わせのハッシュ・Down は service_test.go
//   [x] Run: 後ろの中継は LLM_ROLE=service と宛先を受け取り、ソケットのボリュームを書き込み可で、トークンのフォルダを読み取り専用でマウントする。内側にはつながない
//   [x] Run: 前の中継は LLM_ROLE=front だけを受け取り、ソケットのボリュームを読み取り専用でマウントし、内側のネットワークに自分の名前でつながる
//   [x] Run: トークンのフォルダ（<data>/mcp/<hash>）を 0700 で作る。トークンが無くても起動する
//   [x] Run: トークンのフォルダがシンボリックリンクなら止める。トークンの権限が広ければ止める（エラーの文は前と同じ）
//   [x] Run: goose の設定に、前の中継の URI（http://moatly-svc-<hash>:11434<パス>）を書く
//   [x] Run: エージェントの NO_PROXY に前の中継の名前を足す（プロキシを通さずに届く）
//   [x] Run: エージェントのコンテナにトークンのフォルダをマウントしない・MCP の宛先を渡さない
//   [x] Run: このマシンの MCP で、ローカルの rootless の Podman なら、後ろの中継はそのコンテナだけの pasta
//   [x] Run: MCP の名前が重なれば、何も作らずに止める
//   [x] エージェントの名前 mcp は使えない（moatly mcp がサブコマンドのため）

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/config"
)

func mcpEndpoint(t *testing.T, name, url string) config.ResolvedMCP {
	t.Helper()
	ep, err := config.ParseMCPURL(url)
	if err != nil {
		t.Fatal(err)
	}
	return config.ResolvedMCP{Name: name, URL: url, Endpoint: ep}
}

func TestMCPRelayFor_外の宛先はそのままでHostヘッダーはホスト名だけ(t *testing.T) {
	got := MCPRelayFor(mcpEndpoint(t, "docs", "https://mcp.example/v1/mcp"), "host.containers.internal")
	want := ServiceRelay{Kind: "mcp", Name: "docs", URL: "https://mcp.example/v1/mcp", Upstream: "https://mcp.example:443", HostHeader: "mcp.example", Path: "/v1/mcp"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("MCPRelayFor() = %+v, want %+v", got, want)
	}
}

func TestMCPRelayFor_このマシンのMCPはホストへの名前に置き換える(t *testing.T) {
	got := MCPRelayFor(mcpEndpoint(t, "local", "http://localhost:11997/mcp"), "host.containers.internal")
	if got.Upstream != "http://host.containers.internal:11997" || got.HostHeader != "localhost:11997" || !got.HostAccess {
		t.Errorf("MCPRelayFor() = %+v", got)
	}
}

func TestMCPRelay_後ろの中継の環境変数(t *testing.T) {
	r := MCPRelayFor(mcpEndpoint(t, "docs", "https://mcp.example/mcp"), "h")
	want := map[string]string{"LLM_ROLE": "service", "SVC_KIND": "mcp", "SVC_NAME": "docs", "SVC_UPSTREAM": "https://mcp.example:443",
		"SVC_HOST_HEADER": "mcp.example", "SVC_PATH": "/mcp"}
	if got := r.Env(); !reflect.DeepEqual(got, want) {
		t.Errorf("Env() = %v, want %v", got, want)
	}
}

func TestMCPHash_トークンのフォルダはURLのハッシュで決まる(t *testing.T) {
	const url = "https://mcp.example/mcp"
	h := MCPHash(url)
	sum := sha256.Sum256([]byte(url))
	if h != hex.EncodeToString(sum[:])[:12] {
		t.Errorf("MCPHash = %q", h)
	}
	if MCPHash(url+"/") == h {
		t.Error("URL が違っても同じハッシュ")
	}
	if got := MCPTokenDir("/data", url); got != filepath.Join("/data", "mcp", h) {
		t.Errorf("MCPTokenDir = %q", got)
	}
	if got := MCPTokenPath("/data", url); got != filepath.Join("/data", "mcp", h, "token") {
		t.Errorf("MCPTokenPath = %q", got)
	}
}

const testMCPURL = "https://mcp.example/mcp"

// mcpHost は、設定ファイルに外の MCP（docs → testMCPURL）を 1 つ書いた testHost。
func mcpHost(t *testing.T) *testHost {
	t.Helper()
	h := newTestHost(t)
	h.writeConfig("mcp:\n  docs:\n    url: " + testMCPURL + "\n")
	return h
}

func TestRun_MCPの後ろの中継は宛先を受け取りソケットとトークンのフォルダをマウントし内側にはつながない(t *testing.T) {
	h := mcpHost(t)
	h.mustRun(Options{})
	hash := ServiceHash("mcp", testMCPURL)
	back := h.serviceRun(ServiceBackContainer(hash))
	for _, want := range []string{"LLM_ROLE=service", "SVC_KIND=mcp", "SVC_NAME=docs", "SVC_UPSTREAM=https://mcp.example:443", "SVC_HOST_HEADER=mcp.example", "SVC_PATH=/mcp"} {
		if !hasArgPair(back, "-e", want) {
			t.Errorf("back = %q, want -e %s", back, want)
		}
	}
	if want := "type=volume,src=" + ServiceSocketVolume(hash) + ",dst=/run/moatly-llm"; !hasArgPair(back, "--mount", want) {
		t.Errorf("back = %q, want --mount %s", back, want)
	}
	dir := MCPTokenDir(DataDir(func(string) string { return "" }, h.home), testMCPURL)
	if want := "type=bind,src=" + dir + ",dst=/run/secrets/mcp,readonly"; !hasArgPair(back, "--mount", want) {
		t.Errorf("back = %q, want --mount %s", back, want)
	}
	if !hasArgPair(back, "--network", NetworkEgress) || hasArgPair(back, "--network", InternalNetwork(testMCPSet())) {
		t.Errorf("back = %q, want egress だけ", back)
	}
}

// testMCPSet は、mcpHost の組み合わせのハッシュ。
func testMCPSet() string { return SetHash(nil, testRelay.Hash(), ServiceHash("mcp", testMCPURL)) }

func TestRun_MCPの前の中継は役割だけを受け取り内側のネットワークに自分の名前でつながる(t *testing.T) {
	h := mcpHost(t)
	h.mustRun(Options{})
	hash := ServiceHash("mcp", testMCPURL)
	name := ServiceContainer(hash)
	front := h.serviceRun(name)
	if !hasArgPair(front, "-e", "LLM_ROLE=front") {
		t.Errorf("front = %q, want -e LLM_ROLE=front", front)
	}
	for _, a := range front {
		if strings.HasPrefix(a, "SVC_") || strings.Contains(a, "/run/secrets") {
			t.Errorf("front = %q, want 宛先・トークンを持たない（%s）", front, a)
		}
	}
	if want := "type=volume,src=" + ServiceSocketVolume(hash) + ",dst=/run/moatly-llm,readonly"; !hasArgPair(front, "--mount", want) {
		t.Errorf("front = %q, want --mount %s", front, want)
	}
	if !hasArgPair(front, "--network", InternalNetwork(testMCPSet())+":alias="+name) {
		t.Errorf("front = %q, want 内側のネットワークに別名 %s", front, name)
	}
	if hasArgPair(front, "--network", NetworkEgress) {
		t.Errorf("front = %q, want egress につながない", front)
	}
}

func TestRun_MCPのトークンのフォルダを0700で作りトークンが無くても起動する(t *testing.T) {
	h := mcpHost(t)
	h.mustRun(Options{})
	dir := MCPTokenDir(DataDir(func(string) string { return "" }, h.home), testMCPURL)
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Errorf("%s: %v, %v", dir, fi, err)
	}
}

func TestRun_MCPのトークンのフォルダがリンクかトークンの権限が広ければ止める(t *testing.T) {
	h := mcpHost(t)
	dir := MCPTokenDir(DataDir(func(string) string { return "" }, h.home), testMCPURL)
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(h.work, dir); err != nil {
		t.Fatal(err)
	}
	if err := h.run(Options{}); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("リンク: err = %v", err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("t"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.run(Options{}); err == nil || !strings.Contains(err.Error(), "moatly mcp login docs --token") {
		t.Errorf("権限: err = %v", err)
	}
	if h.execArgs != nil {
		t.Error("止まらずにエージェントを起動した")
	}
}

func TestRun_gooseの設定にMCPの前の中継のURIを書きNO_PROXYに足す(t *testing.T) {
	h := mcpHost(t)
	args := h.mustRun(Options{})
	name := ServiceContainer(ServiceHash("mcp", testMCPURL))
	cfg := h.agentConfig()
	if !strings.Contains(cfg, `uri: "http://`+name+`:11434/mcp"`) {
		t.Errorf("goose config = %s", cfg)
	}
	want := "NO_PROXY=" + RelayName + "," + name + ",localhost,127.0.0.1"
	if !hasArgPair(args, "-e", want) || !hasArgPair(args, "-e", "no_proxy="+strings.TrimPrefix(want, "NO_PROXY=")) {
		t.Errorf("exec = %q, want -e %s", args, want)
	}
}

// agentConfig は、最後に起動したエージェントにマウントした goose の設定の中身。
func (h *testHost) agentConfig() string {
	h.t.Helper()
	for i := 0; i+1 < len(h.execArgs); i++ {
		v := withoutRelabel(h.execArgs[i+1])
		if h.execArgs[i] == "--mount" && strings.HasSuffix(v, ",dst=/home/agent/.config/goose/config.yaml,readonly") {
			src := strings.TrimPrefix(strings.Split(v, ",")[1], "src=")
			b, err := os.ReadFile(src)
			if err != nil {
				h.t.Fatal(err)
			}
			return string(b)
		}
	}
	h.t.Fatalf("exec = %q, want goose の設定のマウント", h.execArgs)
	return ""
}

func TestRun_エージェントのコンテナにMCPのトークンのフォルダも宛先も渡さない(t *testing.T) {
	h := mcpHost(t)
	args := h.mustRun(Options{})
	dir := MCPTokenDir(DataDir(func(string) string { return "" }, h.home), testMCPURL)
	for _, a := range args {
		if strings.Contains(a, dir) || strings.Contains(a, "/run/secrets") || strings.HasPrefix(a, "SVC_") || strings.Contains(a, "mcp.example") {
			t.Errorf("exec = %q, want トークン・宛先を渡さない（%s）", args, a)
		}
	}
}

func TestRun_このマシンのMCPでローカルのrootlessのPodmanなら後ろの中継はpastaで外のMCPはegress(t *testing.T) {
	h := newTestHost(t)
	h.writeConfig("mcp:\n  local:\n    url: http://localhost:11997/mcp\n  docs:\n    url: " + testMCPURL + "\n")
	h.fake.replies[podmanInfoUserNS] = "true false\n"
	h.mustRun(Options{})
	local := h.serviceRun(ServiceBackContainer(ServiceHash("mcp", "http://localhost:11997/mcp")))
	if !hasArgPair(local, "--network", "pasta:--map-host-loopback,169.254.1.2") || hasArgPair(local, "--network", NetworkEgress) {
		t.Errorf("local = %q, want pasta だけ", local)
	}
	if !hasArgPair(local, "-e", "SVC_UPSTREAM=http://host.containers.internal:11997") {
		t.Errorf("local = %q, want ホストへの名前", local)
	}
	remote := h.serviceRun(ServiceBackContainer(ServiceHash("mcp", testMCPURL)))
	if !hasArgPair(remote, "--network", NetworkEgress) {
		t.Errorf("remote = %q, want egress", remote)
	}
}

func TestRun_MCPの名前が重なれば何も作らずに止める(t *testing.T) {
	h := mcpHost(t)
	h.writeProfile("work", "mcp:\n  docs:\n    url: https://other.example/mcp\n")
	err := h.run(Options{Profiles: []string{"work"}})
	if err == nil || !strings.Contains(err.Error(), `profile "work"`) {
		t.Errorf("err = %v", err)
	}
	if h.fake.called("run") || h.execArgs != nil {
		t.Errorf("calls = %q, want 何も作らない", h.fake.calls)
	}
}

func TestLoadAgent_エージェントの名前mcpは使えない(t *testing.T) {
	if _, err := LoadAgent(t.TempDir(), "mcp"); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Errorf("err = %v", err)
	}
}
