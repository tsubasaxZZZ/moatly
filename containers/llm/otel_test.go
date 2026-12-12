package main

// テストリスト（OpenTelemetry の後ろの中継。LLM_ROLE=otel）
//   [x] POST /v1/traces は、上流の <基点のパス>/v1/traces に本文ごと届く
//   [x] signals に無い信号のパス（/v1/metrics など）・ほかのパスは 403（上流に送らない）
//   [x] POST 以外のメソッドは 403
//   [x] 上流には設定の Host ヘッダーを送る。エージェントが名指しした宛先・問い合わせの文字列は送らない
//   [x] エージェントの Authorization・Cookie などは捨てる。Content-Type・Content-Encoding・Accept は送る
//   [x] 設定の headers を付ける
//   [x] 秘密のファイル（Basic … / Bearer …）があれば Authorization に付ける。無ければ付けない
//   [x] 秘密のファイルは要求のたびに読み直す
//   [x] 秘密のファイルの形が違えば 500（上流に送らない）
//   [x] 16 MiB を超える本文は 413（上流に届き切らない）
//   [x] 上流の応答の Set-Cookie・WWW-Authenticate は渡さない
//   [x] 要求ごとにメソッド・パス・状態の番号だけを記録する（本文と秘密は記録しない）
//   [x] LLM_ROLE=otel は OTEL_UPSTREAM・OTEL_HOST_HEADER・OTEL_PATH・OTEL_SIGNALS・OTEL_HEADERS を読む（欠けていれば起動しない）

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// otelUpstream は、受けた要求を記録する偽物の OTLP の受け手。
type otelUpstream struct {
	*httptest.Server
	got    []*http.Request
	bodies [][]byte
}

func newOTelUpstream(t *testing.T) *otelUpstream {
	t.Helper()
	u := &otelUpstream{}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		u.got = append(u.got, r)
		u.bodies = append(u.bodies, b)
		w.Header().Set("Set-Cookie", "s=1")
		w.Header().Set("WWW-Authenticate", "Basic")
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(u.Close)
	return u
}

func (u *otelUpstream) config() OTelConfig {
	return OTelConfig{Upstream: u.URL, HostHeader: "localhost:3000", Path: "/api/public/otel", Signals: []string{"traces"}, Log: io.Discard}
}

// doOTel は、OTel の中継に要求を送り、応答を返す。
func doOTel(t *testing.T, cfg OTelConfig, method, target string, body []byte, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	NewOTelHandler(cfg).ServeHTTP(w, req)
	return w
}

func TestPOSTのv1tracesは上流の基点のパスに本文ごと届く(t *testing.T) {
	u := newOTelUpstream(t)
	body := []byte{0x0a, 0x01, 0x00, 0xff}
	w := doOTel(t, u.config(), http.MethodPost, "/v1/traces", body, "Content-Type", "application/x-protobuf")
	if w.Code != http.StatusOK || len(u.got) != 1 {
		t.Fatalf("code %d, got %d requests", w.Code, len(u.got))
	}
	if p := u.got[0].URL.Path; p != "/api/public/otel/v1/traces" || !bytes.Equal(u.bodies[0], body) {
		t.Errorf("upstream got %s %x", p, u.bodies[0])
	}
}

func Test設定のsignalsに無い信号とほかのパスは403で上流に送らない(t *testing.T) {
	u := newOTelUpstream(t)
	for _, p := range []string{"/v1/metrics", "/v1/logs", "/", "/v1/traces/", "/v1/traces/x", "/api/public/otel/v1/traces", "/V1/traces", "/v1/../v1/traces2", "/v1/spans"} {
		if w := doOTel(t, u.config(), http.MethodPost, p, []byte("x")); w.Code != http.StatusForbidden {
			t.Errorf("%s: code %d", p, w.Code)
		}
	}
	cfg := u.config()
	cfg.Signals = []string{"traces", "metrics", "logs"}
	for _, p := range []string{"/v1/metrics", "/v1/logs"} {
		if w := doOTel(t, cfg, http.MethodPost, p, []byte("x")); w.Code != http.StatusOK {
			t.Errorf("%s with all signals: code %d", p, w.Code)
		}
	}
	if len(u.got) != 2 {
		t.Errorf("upstream got %d requests, want 2", len(u.got))
	}
}

func TestPOST以外のメソッドは403(t *testing.T) {
	u := newOTelUpstream(t)
	for _, m := range []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodOptions, http.MethodHead, "CONNECT"} {
		if w := doOTel(t, u.config(), m, "/v1/traces", nil); w.Code != http.StatusForbidden {
			t.Errorf("%s: code %d", m, w.Code)
		}
	}
	if len(u.got) != 0 {
		t.Errorf("upstream got %d requests", len(u.got))
	}
}

func TestOTelの上流には設定のHostを送り問い合わせの文字列は送らない(t *testing.T) {
	u := newOTelUpstream(t)
	w := doOTel(t, u.config(), http.MethodPost, "http://evil.example/v1/traces?x=1", []byte("x"), "Host", "evil.example")
	if w.Code != http.StatusOK || len(u.got) != 1 {
		t.Fatalf("code %d, got %d", w.Code, len(u.got))
	}
	if got := u.got[0]; got.Host != "localhost:3000" || got.URL.RawQuery != "" {
		t.Errorf("upstream got Host %q, query %q", got.Host, got.URL.RawQuery)
	}
}

func TestOTelのエージェントのAuthorizationなどは捨て本文の形を伝えるヘッダーは送る(t *testing.T) {
	u := newOTelUpstream(t)
	keep := []string{"Content-Type", "application/x-protobuf", "Content-Encoding", "gzip", "Accept", "application/x-protobuf"}
	drop := []string{"Authorization", "Bearer agent-token", "Cookie", "c=1", "X-Forwarded-For", "1.2.3.4", "Proxy-Authorization", "Basic x",
		"X-Langfuse-Ingestion-Version", "agent"}
	doOTel(t, u.config(), http.MethodPost, "/v1/traces", []byte("x"), append(append([]string{}, keep...), drop...)...)
	if len(u.got) != 1 {
		t.Fatalf("got %d", len(u.got))
	}
	h := u.got[0].Header
	for i := 0; i < len(keep); i += 2 {
		if got := h.Get(keep[i]); got != keep[i+1] {
			t.Errorf("%s = %q, want %q", keep[i], got, keep[i+1])
		}
	}
	for i := 0; i < len(drop); i += 2 {
		if got := h.Values(drop[i]); len(got) > 0 {
			t.Errorf("%s = %q, want 送らない", drop[i], got)
		}
	}
}

func TestOTelの設定のheadersを付ける(t *testing.T) {
	u := newOTelUpstream(t)
	cfg := u.config()
	cfg.Headers = map[string]string{"x-langfuse-ingestion-version": "4"}
	doOTel(t, cfg, http.MethodPost, "/v1/traces", []byte("x"), "X-Langfuse-Ingestion-Version", "agent")
	if got := u.got[0].Header.Values("X-Langfuse-Ingestion-Version"); len(got) != 1 || got[0] != "4" {
		t.Errorf("X-Langfuse-Ingestion-Version = %q, want [4]", got)
	}
}

// writeAuth は、認証のファイルを一時のフォルダに書き、そのパスを返す。
func writeAuth(t *testing.T, dir, value string) string {
	t.Helper()
	p := filepath.Join(dir, "auth")
	if err := os.WriteFile(p, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOTelの認証のファイルがあればAuthorizationに付け無ければ付けない(t *testing.T) {
	u := newOTelUpstream(t)
	cfg := u.config()
	dir := t.TempDir()
	cfg.AuthFile = filepath.Join(dir, "auth")
	doOTel(t, cfg, http.MethodPost, "/v1/traces", []byte("x"), "Authorization", "Bearer agent-token")
	writeAuth(t, dir, "Basic cGstbGY6c2stbGY=\n") // ggignore: dummy test value
	doOTel(t, cfg, http.MethodPost, "/v1/traces", []byte("x"))
	// 要求のたびに読み直す
	writeAuth(t, dir, "Bearer tok-2")
	doOTel(t, cfg, http.MethodPost, "/v1/traces", []byte("x"))
	if len(u.got) != 3 {
		t.Fatalf("got %d", len(u.got))
	}
	for i, want := range []string{"", "Basic cGstbGY6c2stbGY=", "Bearer tok-2"} { // ggignore: dummy test value
		if got := u.got[i].Header.Get("Authorization"); got != want {
			t.Errorf("request %d: Authorization = %q, want %q", i, got, want)
		}
	}
}

func TestOTelの認証のファイルの形が違えば500で上流に送らない(t *testing.T) {
	u := newOTelUpstream(t)
	cfg := u.config()
	for _, bad := range []string{"cGs6c2s=", "Digest abc", "Basic a b", "Basic abc\r\nX-Evil: 1", "Bearer ", "Basic"} {
		cfg.AuthFile = writeAuth(t, t.TempDir(), bad)
		if w := doOTel(t, cfg, http.MethodPost, "/v1/traces", []byte("x")); w.Code != http.StatusInternalServerError {
			t.Errorf("%q: code %d", bad, w.Code)
		}
	}
	if len(u.got) != 0 {
		t.Errorf("upstream got %d requests", len(u.got))
	}
}

func TestOTelの16MiBを超える本文は413で上流に届き切らない(t *testing.T) {
	u := newOTelUpstream(t)
	big := bytes.Repeat([]byte("x"), otelMaxBody+1)
	if w := doOTel(t, u.config(), http.MethodPost, "/v1/traces", big); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("code %d", w.Code)
	}
	if len(u.got) != 0 {
		t.Errorf("upstream got %d", len(u.got))
	}
	// 長さを書かない本文（chunked）も、上限を超えた分は上流に届かない
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", io.MultiReader(bytes.NewReader(big)))
	req.ContentLength = -1
	w := httptest.NewRecorder()
	NewOTelHandler(u.config()).ServeHTTP(w, req)
	for i, b := range u.bodies {
		if len(b) > otelMaxBody {
			t.Errorf("request %d: upstream got %d bytes", i, len(b))
		}
	}
	if w.Code == http.StatusOK {
		t.Errorf("chunked: code %d", w.Code)
	}
}

func TestOTelの上流の応答のSetCookieとWWWAuthenticateは渡さない(t *testing.T) {
	u := newOTelUpstream(t)
	w := doOTel(t, u.config(), http.MethodPost, "/v1/traces", []byte("x"))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/x-protobuf" {
		t.Errorf("code %d, Content-Type %q", w.Code, w.Header().Get("Content-Type"))
	}
	for _, k := range []string{"Set-Cookie", "WWW-Authenticate"} {
		if v := w.Header().Values(k); len(v) > 0 {
			t.Errorf("%s = %q, want 渡さない", k, v)
		}
	}
}

func TestOTelは要求ごとにメソッドとパスと状態の番号だけを記録し本文と秘密は記録しない(t *testing.T) {
	u := newOTelUpstream(t)
	var buf strings.Builder
	cfg := u.config()
	cfg.Log = &buf
	cfg.AuthFile = writeAuth(t, t.TempDir(), "Bearer tok-secret")
	doOTel(t, cfg, http.MethodPost, "/v1/traces", []byte("customer-data"))
	doOTel(t, cfg, http.MethodGet, "/v1/metrics", nil)
	got := buf.String()
	for _, want := range []string{"POST /v1/traces 200", "GET /v1/metrics 403"} {
		if !strings.Contains(got, want) {
			t.Errorf("log = %q, want %q", got, want)
		}
	}
	for _, secret := range []string{"customer-data", "tok-secret"} {
		if strings.Contains(got, secret) {
			t.Errorf("log に %q が出た: %q", secret, got)
		}
	}
}
