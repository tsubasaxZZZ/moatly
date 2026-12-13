package main

// テストリスト（後ろの中継 LLM_ROLE=service の種類 mcp。外の MCP。規則は service.go の policies）
//   [x] 設定したパスへの POST は、上流の同じパスに届き、本文もそのまま届く
//   [x] GET・DELETE も通す。ほかのメソッド（PUT など）は 403
//   [x] 設定したパス以外は 403（上流に送らない）
//   [x] 上流には設定の Host ヘッダーを送り、エージェントが名指しした宛先には送らない。問い合わせの文字列は送らない
//   [x] エージェントの Authorization・Cookie は捨てる。MCP に要るヘッダー（Content-Type・Accept・Mcp-Session-Id・
//       Mcp-Protocol-Version・Last-Event-Id）は送る
//   [x] トークンのファイルがあれば Bearer で付ける。無ければ付けない
//   [x] トークンは要求のたびに読み直す
//   [x] トークンに許していない文字があれば 500（上流に送らない）
//   [x] 上流の 401 は 502 に変え、moatly mcp login <名前> を案内する。WWW-Authenticate は渡さない
//   [x] 上流の応答のヘッダー（Mcp-Session-Id など）は渡す。Set-Cookie・WWW-Authenticate は渡さない
//   [x] SSE の応答は溜めずに流す
//   [x] 50 MB を超える本文は上流に届き切らない（413）
//   [x] 要求ごとにメソッド・パス・状態の番号だけを記録する（頭は moatly-svc:）。トークンは記録しない
//   → 環境変数（SVC_KIND など）は main_test.go

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mcpUpstream は、受けた要求を記録する偽物の MCP サーバー。
type mcpUpstream struct {
	*httptest.Server
	got    []*http.Request
	bodies []string
	reply  func(w http.ResponseWriter, r *http.Request) // nil なら {"ok":true}
}

func newMCPUpstream(t *testing.T) *mcpUpstream {
	t.Helper()
	u := &mcpUpstream{}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		u.got = append(u.got, r)
		u.bodies = append(u.bodies, string(b))
		if u.reply != nil {
			u.reply(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(u.Close)
	return u
}

func (u *mcpUpstream) config() ServiceConfig {
	return ServiceConfig{Kind: "mcp", Name: "docs", Upstream: u.URL, HostHeader: "mcp.example", Path: "/mcp"}
}

// doMCP は、MCP の中継に要求を送り、応答を返す。
func doMCP(t *testing.T, cfg ServiceConfig, method, target, body string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	h := NewServiceHandler(cfg)
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, r)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func Test設定したパスへのPOSTは上流の同じパスに本文ごと届く(t *testing.T) {
	u := newMCPUpstream(t)
	w := doMCP(t, u.config(), http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if w.Code != http.StatusOK || len(u.got) != 1 {
		t.Fatalf("code %d, got %d requests", w.Code, len(u.got))
	}
	if u.got[0].Method != http.MethodPost || u.got[0].URL.Path != "/mcp" || u.bodies[0] != `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` {
		t.Errorf("upstream got %s %s %q", u.got[0].Method, u.got[0].URL.Path, u.bodies[0])
	}
}

func TestGETとDELETEも通しほかのメソッドは403(t *testing.T) {
	u := newMCPUpstream(t)
	for _, m := range []string{http.MethodGet, http.MethodDelete} {
		if w := doMCP(t, u.config(), m, "/mcp", ""); w.Code != http.StatusOK {
			t.Errorf("%s: code %d", m, w.Code)
		}
	}
	for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodOptions, http.MethodHead, "CONNECT"} {
		if w := doMCP(t, u.config(), m, "/mcp", ""); w.Code != http.StatusForbidden {
			t.Errorf("%s: code %d", m, w.Code)
		}
	}
	if len(u.got) != 2 {
		t.Errorf("upstream got %d requests, want 2", len(u.got))
	}
}

func Test設定したパス以外は403で上流に送らない(t *testing.T) {
	u := newMCPUpstream(t)
	for _, p := range []string{"/", "/mcp/", "/mcp/x", "/other", "/.well-known/oauth-protected-resource", "/MCP", "/x/../mcp2"} {
		if w := doMCP(t, u.config(), http.MethodPost, p, "{}"); w.Code != http.StatusForbidden {
			t.Errorf("%s: code %d", p, w.Code)
		}
	}
	if len(u.got) != 0 {
		t.Errorf("upstream got %d requests", len(u.got))
	}
}

func Test上流には設定のHostを送りエージェントが名指しした宛先には送らない(t *testing.T) {
	u := newMCPUpstream(t)
	// 絶対形式（プロキシへの要求の形）でほかのホストを名指ししても、設定の上流に送る
	w := doMCP(t, u.config(), http.MethodPost, "http://evil.example/mcp?x=1", "{}", "Host", "evil.example")
	if w.Code != http.StatusOK || len(u.got) != 1 {
		t.Fatalf("code %d, got %d", w.Code, len(u.got))
	}
	if got := u.got[0]; got.Host != "mcp.example" || got.URL.RawQuery != "" {
		t.Errorf("upstream got Host %q, query %q", got.Host, got.URL.RawQuery)
	}
}

func TestエージェントのAuthorizationとCookieは捨てMCPに要るヘッダーは送る(t *testing.T) {
	u := newMCPUpstream(t)
	keep := []string{"Content-Type", "application/json", "Accept", "application/json, text/event-stream",
		"Mcp-Session-Id", "s-1", "Mcp-Protocol-Version", "2025-06-18", "Last-Event-Id", "e-9"}
	drop := []string{"Authorization", "Bearer agent-token", "Cookie", "c=1", "X-Forwarded-For", "1.2.3.4", "Proxy-Authorization", "Basic x"}
	doMCP(t, u.config(), http.MethodPost, "/mcp", "{}", append(append([]string{}, keep...), drop...)...)
	if len(u.got) != 1 {
		t.Fatalf("got %d", len(u.got))
	}
	h := u.got[0].Header
	for i := 0; i < len(keep); i += 2 {
		if h.Get(keep[i]) != keep[i+1] {
			t.Errorf("%s = %q", keep[i], h.Get(keep[i]))
		}
	}
	for i := 0; i < len(drop); i += 2 {
		if v := h.Get(drop[i]); v != "" {
			t.Errorf("%s reached upstream: %q", drop[i], v)
		}
	}
}

func Testトークンのファイルがあれば付け無ければ付けず要求のたびに読み直す(t *testing.T) {
	u := newMCPUpstream(t)
	cfg := u.config()
	cfg.SecretFile = filepath.Join(t.TempDir(), "token")
	doMCP(t, cfg, http.MethodPost, "/mcp", "{}", "Authorization", "Bearer agent-token")
	if err := os.WriteFile(cfg.SecretFile, []byte("tok-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := NewServiceHandler(cfg)
	send := func() {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer agent-token")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	send()
	if err := os.WriteFile(cfg.SecretFile, []byte("tok-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	send()
	want := []string{"", "Bearer tok-1", "Bearer tok-2"}
	if len(u.got) != len(want) {
		t.Fatalf("got %d", len(u.got))
	}
	for i, w := range want {
		if got := u.got[i].Header.Get("Authorization"); got != w {
			t.Errorf("request %d: Authorization %q, want %q", i, got, w)
		}
	}
}

func Testトークンに許していない文字があれば500で上流に送らない(t *testing.T) {
	u := newMCPUpstream(t)
	cfg := u.config()
	cfg.SecretFile = filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(cfg.SecretFile, []byte("tok\r\nX-Injected: 1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := doMCP(t, cfg, http.MethodPost, "/mcp", "{}"); w.Code != http.StatusInternalServerError {
		t.Errorf("code %d", w.Code)
	}
	if len(u.got) != 0 {
		t.Errorf("upstream got %d", len(u.got))
	}
}

func Test上流の401は502に変えmoatly_mcp_loginを案内しWWW_Authenticateを渡さない(t *testing.T) {
	u := newMCPUpstream(t)
	u.reply = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="https://mcp.example/.well-known/oauth-protected-resource"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}
	w := doMCP(t, u.config(), http.MethodPost, "/mcp", "{}")
	if w.Code != http.StatusBadGateway {
		t.Errorf("code %d", w.Code)
	}
	if v := w.Header().Get("WWW-Authenticate"); v != "" {
		t.Errorf("WWW-Authenticate reached the agent: %q", v)
	}
	if body := w.Body.String(); !strings.Contains(body, "moatly mcp login docs") || strings.Contains(body, "oauth-protected-resource") {
		t.Errorf("body %q", body)
	}
}

func Test上流の応答のヘッダーは渡しSet_CookieとWWW_Authenticateは渡さない(t *testing.T) {
	u := newMCPUpstream(t)
	u.reply = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Mcp-Session-Id", "s-42")
		w.Header().Set("Set-Cookie", "sticky=1")
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope"`)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
	}
	w := doMCP(t, u.config(), http.MethodPost, "/mcp", "{}")
	if w.Code != http.StatusForbidden || w.Header().Get("Mcp-Session-Id") != "s-42" {
		t.Errorf("code %d, session %q", w.Code, w.Header().Get("Mcp-Session-Id"))
	}
	for _, k := range []string{"Set-Cookie", "WWW-Authenticate"} {
		if v := w.Header().Get(k); v != "" {
			t.Errorf("%s reached the agent: %q", k, v)
		}
	}
}

func TestSSEの応答は溜めずに流す(t *testing.T) {
	release := make(chan struct{})
	u := newMCPUpstream(t)
	u.reply = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: message\ndata: first\n\n")
		w.(http.Flusher).Flush()
		<-release // 1 つめが届くまで、2 つめを送らない
		_, _ = io.WriteString(w, "data: second\n\n")
	}
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	front := httptest.NewServer(NewServiceHandler(u.config()))
	defer front.Close()
	req, _ := http.NewRequest(http.MethodPost, front.URL+"/mcp", strings.NewReader("{}"))
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got := make(chan string, 1)
	go func() {
		buf := make([]byte, 64)
		n, _ := resp.Body.Read(buf)
		got <- string(buf[:n])
	}()
	select {
	case s := <-got:
		if s != "event: message\ndata: first\n\n" {
			t.Errorf("first = %q", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("1 つめのイベントが、上流が終わる前に届かない（溜めている）")
	}
	close(release)
	if rest, _ := io.ReadAll(resp.Body); string(rest) != "data: second\n\n" {
		t.Errorf("rest = %q", rest)
	}
}

func Test50MBを超える本文は413で上流に送らない(t *testing.T) {
	u := newMCPUpstream(t)
	w := doMCP(t, u.config(), http.MethodPost, "/mcp", strings.Repeat("x", maxBody+1))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("code %d", w.Code)
	}
	if len(u.got) != 0 {
		t.Errorf("upstream got %d", len(u.got))
	}
}

func Test要求ごとにメソッドとパスと状態の番号だけを記録しトークンは記録しない(t *testing.T) {
	u := newMCPUpstream(t)
	var buf strings.Builder
	cfg := u.config()
	cfg.Log = &buf
	cfg.SecretFile = filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(cfg.SecretFile, []byte("tok-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	doMCP(t, cfg, http.MethodPost, "/mcp", `{"params":"customer-data"}`)
	doMCP(t, cfg, http.MethodPost, "/other", `{}`)
	got := buf.String()
	for _, want := range []string{"moatly-svc: ", "POST /mcp 200", "POST /other 403"} {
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
