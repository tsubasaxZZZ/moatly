package launch

// テストリスト（OpenTelemetry の中継。前 moatly-otel-<hash>・後ろ moatly-otelup-<hash>・ソケット moatly-otelsock-<hash>）
//   [x] このマシンの送り先は、ランタイムのホストへの名前に置き換え、Host ヘッダーは localhost:<port>。パスは基点のパス
//   [x] 外の送り先はそのまま。Host ヘッダーは、ポートが初期値ならホスト名だけ
//   [x] 後ろの中継の環境変数は LLM_ROLE=otel・OTEL_UPSTREAM・OTEL_HOST_HEADER・OTEL_PATH・OTEL_SIGNALS・OTEL_HEADERS（秘密は無い）
//   [x] ハッシュは設定の中身（URL・signals・headers）で決まり、どれかが変われば変わる。headers の書き順にはよらない
//   [x] コンテナとボリュームの名前はハッシュで決まる。認証のファイルは <data>/otel/auth
//   [x] 組み合わせのハッシュは、OTel が無ければ前と同じ。あれば行 otel=<hash> を足す
//   [x] エージェントの環境変数: OTEL_EXPORTER_OTLP_ENDPOINT（前の中継）・PROTOCOL・信号ごとの EXPORTER（無いものは none）
//   [x] エージェントの環境変数: capture_content のときだけ OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT=true
//   [x] Run: otel が無ければ、OTel の中継を作らず、OTEL_ の環境変数も渡さない
//   [x] Run: 後ろの中継は LLM_ROLE=otel と宛先を受け取り、ソケットを書き込み可で、認証のフォルダを読み取り専用でマウントする。内側にはつながない
//   [x] Run: 前の中継は LLM_ROLE=front だけを受け取り、内側のネットワークに自分の名前でつながる
//   [x] Run: 認証のフォルダ（<data>/otel）を 0700 で作る。認証が無くても起動する
//   [x] Run: 認証のフォルダがシンボリックリンクなら止める。認証のファイルの権限が広ければ止める
//   [x] Run: エージェントの NO_PROXY に前の中継の名前を足し、OTEL_ の環境変数を渡す
//   [x] Run: エージェントのコンテナに認証のフォルダをマウントしない・送り先を渡さない
//   [x] Run: このマシンの送り先で、ローカルの rootless の Podman なら、後ろの中継はそのコンテナだけの pasta
//   [x] Down: 使われていない OTel の前と後ろの中継とソケットのボリュームを消す。使われていれば残す

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/config"
)

func otelEndpoint(t *testing.T, url string, signals ...string) config.ResolvedOTel {
	t.Helper()
	ep, err := config.ParseOTelURL(url)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) == 0 {
		signals = []string{"traces"}
	}
	return config.ResolvedOTel{URL: url, Endpoint: ep, Signals: signals}
}

func TestOTelRelayFor_このマシンの送り先はホストへの名前に置き換える(t *testing.T) {
	got := OTelRelayFor(otelEndpoint(t, "http://localhost:3000/api/public/otel"), "host.containers.internal")
	want := OTelRelay{URL: "http://localhost:3000/api/public/otel", Upstream: "http://host.containers.internal:3000", HostHeader: "localhost:3000",
		Path: "/api/public/otel", Signals: []string{"traces"}, HostAccess: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("OTelRelayFor() = %+v, want %+v", got, want)
	}
}

func TestOTelRelay_後ろの中継の環境変数(t *testing.T) {
	o := otelEndpoint(t, "http://localhost:3000/api/public/otel", "traces", "logs")
	o.Headers = map[string]string{"x-langfuse-ingestion-version": "4"}
	o.CaptureContent = true
	want := map[string]string{"LLM_ROLE": "otel", "OTEL_UPSTREAM": "http://h:3000", "OTEL_HOST_HEADER": "localhost:3000",
		"OTEL_PATH": "/api/public/otel", "OTEL_SIGNALS": "traces,logs", "OTEL_HEADERS": `{"x-langfuse-ingestion-version":"4"}`}
	if got := OTelRelayFor(o, "h").Env(); !reflect.DeepEqual(got, want) {
		t.Errorf("Env() = %v, want %v", got, want)
	}
	// headers が無ければ空
	if got := OTelRelayFor(otelEndpoint(t, "http://localhost:4318"), "h").Env(); got["OTEL_HEADERS"] != "" || got["OTEL_PATH"] != "" {
		t.Errorf("Env() = %v, want 空の OTEL_HEADERS・OTEL_PATH", got)
	}
}

func TestOTelRelay_ハッシュは設定の中身で決まりheadersの書き順にはよらない(t *testing.T) {
	base := otelEndpoint(t, "http://localhost:3000/api/public/otel")
	base.Headers = map[string]string{"a": "1", "b": "2"}
	h := OTelRelayFor(base, "h").Hash()
	if !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(h) {
		t.Fatalf("Hash() = %q", h)
	}
	same := base
	same.Headers = map[string]string{"b": "2", "a": "1"}
	if got := OTelRelayFor(same, "h").Hash(); got != h {
		t.Errorf("headers の順で変わる: %s != %s", got, h)
	}
	for name, o := range map[string]config.ResolvedOTel{
		"URL":     otelEndpoint(t, "http://localhost:3001/api/public/otel"),
		"signals": func() config.ResolvedOTel { o := base; o.Signals = []string{"traces", "logs"}; return o }(),
		"headers": func() config.ResolvedOTel { o := base; o.Headers = map[string]string{"a": "1", "b": "3"}; return o }(),
	} {
		if got := OTelRelayFor(o, "h").Hash(); got == h {
			t.Errorf("%s が変わっても同じハッシュ", name)
		}
	}
}

func TestOTelの名前と認証の場所(t *testing.T) {
	const h = "0123456789ab"
	if OTelContainer(h) != "moatly-otel-"+h || OTelBackContainer(h) != "moatly-otelup-"+h || OTelSocketVolume(h) != "moatly-otelsock-"+h {
		t.Errorf("names: %s %s %s", OTelContainer(h), OTelBackContainer(h), OTelSocketVolume(h))
	}
	if got := OTelAuthPath("/data"); got != filepath.Join("/data", "otel", "auth") {
		t.Errorf("OTelAuthPath = %q", got)
	}
}

func TestSetHashOTel_OTelが無ければ前と同じであれば行otelを足す(t *testing.T) {
	if got, want := SetHashOTel([]string{"a.example:443"}, "r", "", "aaa"), SetHash([]string{"a.example:443"}, "r", "aaa"); got != want {
		t.Errorf("OTel なし: %s != %s", got, want)
	}
	// 式: SetHash の行のあとに otel=<hash> の行（tests/integration も同じ式）
	sum := sha256.Sum256([]byte("a.example:443\nrelay=r\nmcp=aaa\notel=ooo"))
	if got := SetHashOTel([]string{"a.example:443"}, "r", "ooo", "aaa"); got != hex.EncodeToString(sum[:])[:12] {
		t.Errorf("SetHashOTel = %s", got)
	}
}

func TestOTelRelay_エージェントの環境変数は前の中継を指し信号ごとのexporterを決める(t *testing.T) {
	o := otelEndpoint(t, "http://localhost:3000/api/public/otel", "traces", "logs")
	r := OTelRelayFor(o, "h")
	want := map[string]string{
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://" + OTelContainer(r.Hash()) + ":11434",
		"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
		"OTEL_TRACES_EXPORTER":        "otlp",
		"OTEL_METRICS_EXPORTER":       "none",
		"OTEL_LOGS_EXPORTER":          "otlp",
	}
	if got := r.AgentEnv(); !reflect.DeepEqual(got, want) {
		t.Errorf("AgentEnv() = %v, want %v", got, want)
	}
	o.CaptureContent = true
	if got := OTelRelayFor(o, "h").AgentEnv()["OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT"]; got != "true" {
		t.Errorf("capture_content: %q, want true", got)
	}
}

const testOTelURL = "http://localhost:3000/api/public/otel"

// otelHost は、設定ファイルに otel: を書いた testHost。
func otelHost(t *testing.T) *testHost {
	t.Helper()
	h := newTestHost(t)
	h.writeConfig("otel:\n  endpoint: " + testOTelURL + "\n  headers:\n    x-langfuse-ingestion-version: \"4\"\n")
	return h
}

// testOTelRelay は、otelHost の OTel の中継。
func testOTelRelay(t *testing.T) OTelRelay {
	o := otelEndpoint(t, testOTelURL)
	o.Headers = map[string]string{"x-langfuse-ingestion-version": "4"}
	return OTelRelayFor(o, "host.containers.internal")
}

func TestRun_otelが無ければOTelの中継を作らずOTELの環境変数も渡さない(t *testing.T) {
	h := newTestHost(t)
	args := h.mustRun(Options{})
	for _, c := range h.fake.calls {
		if strings.Contains(strings.Join(c, " "), "moatly-otel") {
			t.Errorf("call %q, want OTel の中継を作らない", c)
		}
	}
	for _, a := range args {
		if strings.HasPrefix(a, "OTEL_") {
			t.Errorf("exec = %q, want OTEL_ を渡さない（%s）", args, a)
		}
	}
}

func TestRun_OTelの後ろの中継は宛先を受け取りソケットと認証のフォルダをマウントし内側にはつながない(t *testing.T) {
	h := otelHost(t)
	h.mustRun(Options{})
	r := testOTelRelay(t)
	back := h.serviceRun(OTelBackContainer(r.Hash()))
	for _, want := range []string{"LLM_ROLE=otel", "OTEL_UPSTREAM=http://host.containers.internal:3000", "OTEL_HOST_HEADER=localhost:3000",
		"OTEL_PATH=/api/public/otel", "OTEL_SIGNALS=traces", `OTEL_HEADERS={"x-langfuse-ingestion-version":"4"}`} {
		if !hasArgPair(back, "-e", want) {
			t.Errorf("back = %q, want -e %s", back, want)
		}
	}
	if want := "type=volume,src=" + OTelSocketVolume(r.Hash()) + ",dst=/run/moatly-llm"; !hasArgPair(back, "--mount", want) {
		t.Errorf("back = %q, want --mount %s", back, want)
	}
	dir := OTelAuthDir(DataDir(func(string) string { return "" }, h.home))
	if want := "type=bind,src=" + dir + ",dst=/run/secrets/otel,readonly"; !hasArgPair(back, "--mount", want) {
		t.Errorf("back = %q, want --mount %s", back, want)
	}
	if !hasArgPair(back, "--network", NetworkEgress) || hasArgPair(back, "--network", InternalNetwork(testOTelSet(t))) {
		t.Errorf("back = %q, want egress だけ", back)
	}
}

// testOTelSet は、otelHost の組み合わせのハッシュ。
func testOTelSet(t *testing.T) string {
	return SetHashOTel(nil, testRelay.Hash(), testOTelRelay(t).Hash())
}

func TestRun_エージェントのNO_PROXYにOTelの前の中継を足しOTELの環境変数を渡す(t *testing.T) {
	h := otelHost(t)
	args := h.mustRun(Options{})
	name := OTelContainer(testOTelRelay(t).Hash())
	for _, want := range []string{"NO_PROXY=" + RelayName + "," + name + ",localhost,127.0.0.1",
		"OTEL_EXPORTER_OTLP_ENDPOINT=http://" + name + ":11434", "OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf",
		"OTEL_TRACES_EXPORTER=otlp", "OTEL_METRICS_EXPORTER=none", "OTEL_LOGS_EXPORTER=none"} {
		if !hasArgPair(args, "-e", want) {
			t.Errorf("exec に -e %s が無い", want)
		}
	}
	for _, a := range args {
		if strings.HasPrefix(a, "OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT") {
			t.Errorf("exec = %q, want capture_content が無ければ渡さない", args)
		}
	}
}

func TestDown_使われていないOTelの前と後ろの中継とソケットを消し使われていれば残す(t *testing.T) {
	const used, unused = "aaaaaaaaaaaa", "bbbbbbbbbbbb"
	w := newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).
		container(OTelContainer(used), "", InternalNetwork(setA)).
		container(OTelBackContainer(used), "", NetworkEgress).
		container(OTelContainer(unused), "", InternalNetwork(setB)).
		container(OTelBackContainer(unused), "", NetworkEgress).
		networks(NetworkEgress, InternalNetwork(setA), InternalNetwork(setB)).
		volumes(OTelSocketVolume(used), OTelSocketVolume(unused))
	r, err := w.down("", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"container " + OTelContainer(unused), "container " + OTelBackContainer(unused), "volume " + OTelSocketVolume(unused)} {
		if !slices.Contains(names(r.Removed), want) {
			t.Errorf("Removed = %q, want %s", names(r.Removed), want)
		}
	}
	for _, want := range []string{"container " + OTelContainer(used), "container " + OTelBackContainer(used), "volume " + OTelSocketVolume(used)} {
		if !slices.Contains(names(r.Kept), want) {
			t.Errorf("Kept = %q, want %s", names(r.Kept), want)
		}
	}
	if !w.f.calledAfter("rm -f "+OTelBackContainer(unused), "volume rm "+OTelSocketVolume(unused)) {
		t.Errorf("calls = %q", w.f.calls)
	}
}

func TestRun_OTelの前の中継は役割だけを受け取り内側のネットワークに自分の名前でつながる(t *testing.T) {
	h := otelHost(t)
	h.mustRun(Options{})
	r := testOTelRelay(t)
	name := OTelContainer(r.Hash())
	front := h.serviceRun(name)
	if !hasArgPair(front, "-e", "LLM_ROLE=front") {
		t.Errorf("front = %q, want -e LLM_ROLE=front", front)
	}
	for _, a := range front {
		if strings.HasPrefix(a, "OTEL_") || strings.Contains(a, "/run/secrets") {
			t.Errorf("front = %q, want 宛先・認証を持たない（%s）", front, a)
		}
	}
	if want := "type=volume,src=" + OTelSocketVolume(r.Hash()) + ",dst=/run/moatly-llm,readonly"; !hasArgPair(front, "--mount", want) {
		t.Errorf("front = %q, want --mount %s", front, want)
	}
	if !hasArgPair(front, "--network", InternalNetwork(testOTelSet(t))+":alias="+name) || hasArgPair(front, "--network", NetworkEgress) {
		t.Errorf("front = %q, want 内側のネットワークだけに別名 %s", front, name)
	}
}

func TestRun_OTelの認証のフォルダを0700で作り認証が無くても起動する(t *testing.T) {
	h := otelHost(t)
	h.mustRun(Options{})
	dir := OTelAuthDir(DataDir(func(string) string { return "" }, h.home))
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Errorf("%s: %v, %v", dir, fi, err)
	}
}

func TestRun_OTelの認証のフォルダがリンクか認証の権限が広ければ止める(t *testing.T) {
	h := otelHost(t)
	data := DataDir(func(string) string { return "" }, h.home)
	dir := OTelAuthDir(data)
	if err := os.MkdirAll(data, 0o700); err != nil {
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
	if err := os.WriteFile(OTelAuthPath(data), []byte("Bearer t"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.run(Options{}); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("権限: err = %v", err)
	}
	if h.execArgs != nil {
		t.Error("止まらずにエージェントを起動した")
	}
}

func TestRun_エージェントのコンテナにOTelの認証のフォルダも送り先も渡さない(t *testing.T) {
	h := otelHost(t)
	args := h.mustRun(Options{})
	dir := OTelAuthDir(DataDir(func(string) string { return "" }, h.home))
	for _, a := range args {
		if strings.Contains(a, dir) || strings.Contains(a, "/run/secrets") || strings.Contains(a, "localhost:3000") ||
			strings.Contains(a, "api/public/otel") || strings.Contains(a, "x-langfuse") || strings.HasPrefix(a, "OTEL_UPSTREAM") {
			t.Errorf("exec に認証・送り先がある（%s）", a)
		}
	}
}

func TestRun_このマシンのOTelでローカルのrootlessのPodmanなら後ろの中継はpasta(t *testing.T) {
	h := otelHost(t)
	h.fake.replies[podmanInfoUserNS] = "true false\n"
	h.mustRun(Options{})
	back := h.serviceRun(OTelBackContainer(testOTelRelay(t).Hash()))
	if !hasArgPair(back, "--network", "pasta:--map-host-loopback,169.254.1.2") || hasArgPair(back, "--network", NetworkEgress) {
		t.Errorf("back = %q, want pasta だけ", back)
	}
}
