package launch

// テストリスト（LLM の中継 moatly-llm の宛先を決める）
//   [x] このマシン（localhost）の宛先は、ランタイムのホストへの名前に置き換え、Host ヘッダーは localhost:<port> のまま
//   [x] 127.0.0.1・::1 も同じ（Host ヘッダーは localhost:<port>）
//   [x] 外の宛先はそのまま。Host ヘッダーは、ポートが初期値ならホスト名だけ
//   [x] パスの末尾の / は落として LLM_PREFIX にする
//   [x] /api/version に答えれば mode は ollama、答えなければ openai
//   [x] /api/version に届かなければ（答えないのではなく）エラーを返す
//   [x] 届かなければ openai とみなさずにエラーを返す（2026-12-06 に変えた。前は警告を 1 行出して openai とみなした）
//   [x] Ollama かどうかは、ホストから見た元の URL で確かめる
//   [x] 中継のコンテナに渡す環境変数（LLM_MODE・LLM_UPSTREAM・LLM_HOST_HEADER・LLM_PREFIX）
//   [x] 中継は設定の model を持ち、LLM_MODEL で渡す（中継が本文の model をこれに書き換える）
//   [x] 中継のハッシュ（12 桁）は mode・上流・Host ヘッダー・prefix・model で決まり、どれかが違えば変わる
//   [x] 中継のコンテナの名前は moatly-llm-<ハッシュ>
//   [x] llm.insecure_skip_verify なら、中継は InsecureSkipVerify を持ち、Ollama かの確かめも証明書を確かめずに行う
//   [x] InsecureSkipVerify なら LLM_INSECURE_SKIP_VERIFY=1 を渡す。そうでなければ渡さない（中継は無ければ確かめる）
//   [x] InsecureSkipVerify はハッシュに入る（確かめる中継と確かめない中継を取り違えない）。false なら前と同じハッシュ（動いている中継の名前を変えない）
//   [x] IsOllama は、insecure なら自己署名の https にも届き、そうでなければ届かない

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/config"
)

func endpoint(t *testing.T, url string) config.LLMEndpoint {
	t.Helper()
	ep, err := config.ParseLLMURL(url)
	if err != nil {
		t.Fatal(err)
	}
	return config.LLMEndpoint{Endpoint: ep, URL: url, Model: "m", Context: 1}
}

func notOllama(string, LLMTLS) (bool, error) { return false, nil }

func TestRelayFor_localhostはホストへの名前に置き換えHostヘッダーはそのまま(t *testing.T) {
	got, _ := RelayFor(endpoint(t, "http://localhost:11434/v1"), LLMTLS{}, "host.containers.internal", notOllama)
	want := Relay{Mode: "openai", Upstream: "http://host.containers.internal:11434", HostHeader: "localhost:11434", Prefix: "/v1", Model: "m", HostAccess: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RelayFor() = %+v, want %+v", got, want)
	}
}

func TestRelayFor_127001とIPv6のループバックもlocalhostのHostヘッダーで送る(t *testing.T) {
	for _, u := range []string{"http://127.0.0.1:8080/v1", "http://[::1]:8080/v1"} {
		got, _ := RelayFor(endpoint(t, u), LLMTLS{}, "host.containers.internal", notOllama)
		if got.Upstream != "http://host.containers.internal:8080" || got.HostHeader != "localhost:8080" {
			t.Errorf("%s: RelayFor() = %+v", u, got)
		}
	}
}

func TestRelayFor_外の宛先はそのままで初期値のポートならHostヘッダーはホスト名だけ(t *testing.T) {
	got, _ := RelayFor(endpoint(t, "https://api.example.com/v1/"), LLMTLS{}, "host.containers.internal", notOllama)
	want := Relay{Mode: "openai", Upstream: "https://api.example.com:443", HostHeader: "api.example.com", Prefix: "/v1", Model: "m"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RelayFor() = %+v, want %+v", got, want)
	}
	got, _ = RelayFor(endpoint(t, "https://api.example.com:8443/v1"), LLMTLS{}, "x", notOllama)
	if got.HostHeader != "api.example.com:8443" {
		t.Errorf("HostHeader = %q, want api.example.com:8443", got.HostHeader)
	}
}

func TestRelayFor_Ollamaならmodeはollamaでホストから見た元のURLで確かめる(t *testing.T) {
	var asked string
	got, _ := RelayFor(endpoint(t, "http://localhost:11434/v1"), LLMTLS{}, "host.containers.internal", func(u string, _ LLMTLS) (bool, error) {
		asked = u
		return true, nil
	})
	if got.Mode != "ollama" {
		t.Errorf("Mode = %q, want ollama", got.Mode)
	}
	if asked != "http://localhost:11434" {
		t.Errorf("確かめた URL = %q, want http://localhost:11434", asked)
	}
}

func TestRelay_Env_中継のコンテナに渡す環境変数(t *testing.T) {
	r := Relay{Mode: "ollama", Upstream: "http://h:1", HostHeader: "localhost:1", Prefix: "/v1", Model: "qwen3:8b"}
	want := map[string]string{"LLM_MODE": "ollama", "LLM_UPSTREAM": "http://h:1", "LLM_HOST_HEADER": "localhost:1", "LLM_PREFIX": "/v1", "LLM_MODEL": "qwen3:8b"}
	if got := r.Env(); !reflect.DeepEqual(got, want) {
		t.Errorf("Env() = %v, want %v", got, want)
	}
}

func TestIsOllama_apiversionにversionを返せばOllamaとみなす(t *testing.T) {
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/version" {
			w.Write([]byte(`{"version":"0.40.21"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer ollama.Close()
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	if ok, err := IsOllama(ollama.URL, LLMTLS{}); !ok || err != nil {
		t.Errorf("Ollama の偽物で %v, %v", ok, err)
	}
	if ok, err := IsOllama(other.URL, LLMTLS{}); ok || err != nil {
		t.Errorf("404 を返すサーバーで %v, %v（届いたのでエラーではない）", ok, err)
	}
	if ok, err := IsOllama("http://127.0.0.1:1", LLMTLS{}); ok || err == nil {
		t.Errorf("届かない宛先で %v, %v, want false とエラー", ok, err)
	}
}

func unreachable(string, LLMTLS) (bool, error) { return false, errors.New("connection refused") }

func TestRelayFor_届かなければopenaiとみなさずにエラーを返す(t *testing.T) {
	_, err := RelayFor(endpoint(t, "http://localhost:11434/v1"), LLMTLS{}, "host.containers.internal", unreachable)
	want := "cannot reach http://localhost:11434: connection refused"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("RelayFor error = %v, want %q", err, want)
	}
}

func TestRelay_Hash_中継の中身で決まりどれかが違えば変わる(t *testing.T) {
	base := Relay{Mode: "ollama", Upstream: "http://h:1", HostHeader: "localhost:1", Prefix: "/v1", Model: "m", HostAccess: true}
	h := base.Hash()
	if len(h) != 12 || strings.Trim(h, "0123456789abcdef") != "" {
		t.Fatalf("Hash() = %q, want 12 桁の 16 進", h)
	}
	if base.Hash() != h {
		t.Error("同じ中身で違うハッシュ")
	}
	for name, r := range map[string]Relay{
		"mode":   {Mode: "openai", Upstream: "http://h:1", HostHeader: "localhost:1", Prefix: "/v1", Model: "m", HostAccess: true},
		"上流":     {Mode: "ollama", Upstream: "http://h:2", HostHeader: "localhost:1", Prefix: "/v1", Model: "m", HostAccess: true},
		"Host":   {Mode: "ollama", Upstream: "http://h:1", HostHeader: "localhost:2", Prefix: "/v1", Model: "m", HostAccess: true},
		"prefix": {Mode: "ollama", Upstream: "http://h:1", HostHeader: "localhost:1", Prefix: "/v2", Model: "m", HostAccess: true},
		"model":  {Mode: "ollama", Upstream: "http://h:1", HostHeader: "localhost:1", Prefix: "/v1", Model: "n", HostAccess: true},
		// 区切りをずらしても同じにならない
		"区切り": {Mode: "ollama", Upstream: "http://h:1", HostHeader: "localhost:1", Prefix: "/v1\nm", Model: "", HostAccess: true},
	} {
		if r.Hash() == h {
			t.Errorf("%s が違うのに同じハッシュ", name)
		}
	}
}

func TestRelayFor_insecure_skip_verifyなら中継が持ちOllamaかの確かめも証明書を確かめない(t *testing.T) {
	ep := endpoint(t, "https://llm.example.com/v1")
	ep.InsecureSkipVerify = true
	var asked []bool
	got, err := RelayFor(ep, LLMTLS{InsecureSkipVerify: true}, "host.containers.internal", func(_ string, t LLMTLS) (bool, error) {
		asked = append(asked, t.InsecureSkipVerify)
		return false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.InsecureSkipVerify {
		t.Error("Relay.InsecureSkipVerify = false, want true")
	}
	if !reflect.DeepEqual(asked, []bool{true}) {
		t.Errorf("isOllama に渡した insecure = %v, want [true]", asked)
	}
	asked = nil
	if got, _ := RelayFor(endpoint(t, "https://llm.example.com/v1"), LLMTLS{}, "h", func(_ string, t LLMTLS) (bool, error) {
		asked = append(asked, t.InsecureSkipVerify)
		return false, nil
	}); got.InsecureSkipVerify || !reflect.DeepEqual(asked, []bool{false}) {
		t.Errorf("書かなければ: InsecureSkipVerify = %v, insecure = %v; want false, [false]", got.InsecureSkipVerify, asked)
	}
}

func TestRelay_Env_InsecureSkipVerifyならLLM_INSECURE_SKIP_VERIFYは1でそうでなければ渡さない(t *testing.T) {
	r := Relay{Mode: "openai", Upstream: "https://h:443", HostHeader: "h", Prefix: "/v1", Model: "m", InsecureSkipVerify: true}
	if v, ok := r.Env()["LLM_INSECURE_SKIP_VERIFY"]; !ok || v != "1" {
		t.Errorf("LLM_INSECURE_SKIP_VERIFY = %q, %v; want 1", v, ok)
	}
	r.InsecureSkipVerify = false
	if v, ok := r.Env()["LLM_INSECURE_SKIP_VERIFY"]; ok {
		t.Errorf("確かめるのに LLM_INSECURE_SKIP_VERIFY = %q を渡す", v)
	}
}

func TestRelay_Hash_InsecureSkipVerifyはハッシュに入りfalseなら前と同じ(t *testing.T) {
	r := Relay{Mode: "openai", Upstream: "https://h:443", HostHeader: "h", Prefix: "/v1", Model: "m"}
	// 前の式（mode・上流・Host ヘッダー・prefix・model を改行でつないだものの SHA-256 の先頭 12 桁）
	sum := sha256.Sum256([]byte("openai\nhttps://h:443\nh\n/v1\nm"))
	if want := hex.EncodeToString(sum[:])[:12]; r.Hash() != want {
		t.Errorf("false のハッシュ = %s, want 前と同じ %s", r.Hash(), want)
	}
	insecure := r
	insecure.InsecureSkipVerify = true
	if insecure.Hash() == r.Hash() {
		t.Error("確かめない中継が、確かめる中継と同じハッシュ")
	}
}

func TestIsOllama_insecureなら自己署名のhttpsにも届きそうでなければ届かない(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":"0.40.21"}`))
	}))
	defer srv.Close()
	if ok, err := IsOllama(srv.URL, LLMTLS{InsecureSkipVerify: true}); !ok || err != nil {
		t.Errorf("insecure: %v, %v; want true, nil", ok, err)
	}
	if _, err := IsOllama(srv.URL, LLMTLS{}); err == nil {
		t.Error("証明書を確かめるのに、自己署名の相手に届いた")
	}
}

func TestRelayContainer_中継の名前はmoatly_llmとハッシュ(t *testing.T) {
	if got := RelayContainer("0123456789ab"); got != "moatly-llm-0123456789ab" {
		t.Errorf("RelayContainer() = %q", got)
	}
}
