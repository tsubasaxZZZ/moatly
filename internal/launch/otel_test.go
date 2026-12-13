package launch

// テストリスト（OpenTelemetry の中継。種類 otel の service: 前 moatly-svc-<hash>・後ろ moatly-svcup-<hash>・ソケット moatly-svcsock-<hash>）
//   [x] このマシンの送り先は、ランタイムのホストへの名前に置き換え、Host ヘッダーは localhost:<port>。パスは基点のパス
//   [x] 後ろの中継の環境変数は LLM_ROLE=service・SVC_KIND=otel・SVC_UPSTREAM・SVC_HOST_HEADER・SVC_PATH（名前・秘密は無い）
//   [x] 認証のファイルは <data>/otel/auth
//   [x] エージェントの環境変数: OTEL_EXPORTER_OTLP_ENDPOINT（前の中継）・PROTOCOL・traces は otlp、metrics・logs は none
//   [x] エージェントの環境変数: capture_content のときだけ OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT=true
//   → 中継のハッシュ・名前・組み合わせのハッシュ・Down は service_test.go
//   [x] Run: otel が無ければ、OTel の中継を作らず、OTEL_ の環境変数も渡さない
//   [x] Run: 後ろの中継は LLM_ROLE=service と宛先を受け取り、ソケットを書き込み可で、認証のフォルダを読み取り専用でマウントする。内側にはつながない
//   [x] Run: 前の中継は LLM_ROLE=front だけを受け取り、内側のネットワークに自分の名前でつながる
//   [x] Run: 認証のフォルダ（<data>/otel）を 0700 で作る。認証が無くても起動する
//   [x] Run: 認証のフォルダがシンボリックリンクなら止める。認証のファイルの権限が広ければ止める（エラーの文は前と同じ）
//   [x] Run: エージェントの NO_PROXY に前の中継の名前を足し、OTEL_ の環境変数を渡す（定義の env より優先）
//   [x] Run: エージェントのコンテナに認証のフォルダをマウントしない・送り先を渡さない
//   [x] Run: このマシンの送り先で、ローカルの rootless の Podman なら、後ろの中継はそのコンテナだけの pasta

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/config"
)

func otelEndpoint(t *testing.T, url string) config.ResolvedOTel {
	t.Helper()
	ep, err := config.ParseOTelURL(url)
	if err != nil {
		t.Fatal(err)
	}
	return config.ResolvedOTel{URL: url, Endpoint: ep}
}

func TestOTelRelayFor_このマシンの送り先はホストへの名前に置き換える(t *testing.T) {
	got := OTelRelayFor(otelEndpoint(t, "http://localhost:3000/api/public/otel"), "host.containers.internal")
	want := ServiceRelay{Kind: "otel", URL: "http://localhost:3000/api/public/otel", Upstream: "http://host.containers.internal:3000", HostHeader: "localhost:3000",
		Path: "/api/public/otel", HostAccess: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("OTelRelayFor() = %+v, want %+v", got, want)
	}
}

func TestOTelRelay_後ろの中継の環境変数(t *testing.T) {
	want := map[string]string{"LLM_ROLE": "service", "SVC_KIND": "otel", "SVC_UPSTREAM": "http://h:3000", "SVC_HOST_HEADER": "localhost:3000",
		"SVC_PATH": "/api/public/otel"}
	if got := OTelRelayFor(otelEndpoint(t, "http://localhost:3000/api/public/otel"), "h").Env(); !reflect.DeepEqual(got, want) {
		t.Errorf("Env() = %v, want %v", got, want)
	}
	// 基点のパスが無ければ空
	if got := OTelRelayFor(otelEndpoint(t, "http://localhost:4318"), "h").Env(); got["SVC_PATH"] != "" {
		t.Errorf("Env() = %v, want 空の SVC_PATH", got)
	}
}

func TestOTelの認証の場所(t *testing.T) {
	if got := OTelAuthPath("/data"); got != filepath.Join("/data", "otel", "auth") {
		t.Errorf("OTelAuthPath = %q", got)
	}
}

func TestOTelAgentEnv_エージェントの環境変数は前の中継を指しtracesだけを送る(t *testing.T) {
	r := OTelRelayFor(otelEndpoint(t, "http://localhost:3000/api/public/otel"), "h")
	want := map[string]string{
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://" + ServiceContainer(r.Hash()) + ":11434",
		"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
		"OTEL_TRACES_EXPORTER":        "otlp",
		"OTEL_METRICS_EXPORTER":       "none",
		"OTEL_LOGS_EXPORTER":          "none",
	}
	if got := OTelAgentEnv(r, false); !reflect.DeepEqual(got, want) {
		t.Errorf("OTelAgentEnv() = %v, want %v", got, want)
	}
	if got := OTelAgentEnv(r, true)["OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT"]; got != "true" {
		t.Errorf("capture_content: %q, want true", got)
	}
}

const testOTelURL = "http://localhost:3000/api/public/otel"

// otelHost は、設定ファイルに otel: を書いた testHost。
func otelHost(t *testing.T) *testHost {
	t.Helper()
	h := newTestHost(t)
	h.writeConfig("otel:\n  endpoint: " + testOTelURL + "\n")
	return h
}

// testOTelRelay は、otelHost の OTel の中継。
func testOTelRelay(t *testing.T) ServiceRelay {
	return OTelRelayFor(otelEndpoint(t, testOTelURL), "host.containers.internal")
}

func TestRun_otelが無ければOTelの中継を作らずOTELの環境変数も渡さない(t *testing.T) {
	h := newTestHost(t)
	args := h.mustRun(Options{})
	for _, c := range h.fake.calls {
		if strings.Contains(strings.Join(c, " "), "moatly-svc") {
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
	back := h.serviceRun(ServiceBackContainer(r.Hash()))
	for _, want := range []string{"LLM_ROLE=service", "SVC_KIND=otel", "SVC_UPSTREAM=http://host.containers.internal:3000", "SVC_HOST_HEADER=localhost:3000",
		"SVC_PATH=/api/public/otel"} {
		if !hasArgPair(back, "-e", want) {
			t.Errorf("back = %q, want -e %s", back, want)
		}
	}
	if want := "type=volume,src=" + ServiceSocketVolume(r.Hash()) + ",dst=/run/moatly-llm"; !hasArgPair(back, "--mount", want) {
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
	return SetHash(nil, testRelay.Hash(), testOTelRelay(t).Hash())
}

func TestRun_エージェントのNO_PROXYにOTelの前の中継を足しOTELの環境変数を渡す(t *testing.T) {
	h := otelHost(t)
	args := h.mustRun(Options{})
	name := ServiceContainer(testOTelRelay(t).Hash())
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

func TestRun_OTelの前の中継は役割だけを受け取り内側のネットワークに自分の名前でつながる(t *testing.T) {
	h := otelHost(t)
	h.mustRun(Options{})
	r := testOTelRelay(t)
	name := ServiceContainer(r.Hash())
	front := h.serviceRun(name)
	if !hasArgPair(front, "-e", "LLM_ROLE=front") {
		t.Errorf("front = %q, want -e LLM_ROLE=front", front)
	}
	for _, a := range front {
		if strings.HasPrefix(a, "SVC_") || strings.HasPrefix(a, "OTEL_") || strings.Contains(a, "/run/secrets") {
			t.Errorf("front = %q, want 宛先・認証を持たない（%s）", front, a)
		}
	}
	if want := "type=volume,src=" + ServiceSocketVolume(r.Hash()) + ",dst=/run/moatly-llm,readonly"; !hasArgPair(front, "--mount", want) {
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
			strings.Contains(a, "api/public/otel") || strings.HasPrefix(a, "SVC_") {
			t.Errorf("exec に認証・送り先がある（%s）", a)
		}
	}
}

func TestRun_このマシンのOTelでローカルのrootlessのPodmanなら後ろの中継はpasta(t *testing.T) {
	h := otelHost(t)
	h.fake.replies[podmanInfoUserNS] = "true false\n"
	h.mustRun(Options{})
	back := h.serviceRun(ServiceBackContainer(testOTelRelay(t).Hash()))
	if !hasArgPair(back, "--network", "pasta:--map-host-loopback,169.254.1.2") || hasArgPair(back, "--network", NetworkEgress) {
		t.Errorf("back = %q, want pasta だけ", back)
	}
}
