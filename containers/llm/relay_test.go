package main

// テストリスト（LLM の中継 moatly-llm）
//   [x] GET /v1/models は上流の <prefix>/models に届く
//   [x] 許していないパスは 403、許したパスでもメソッドが違えば 403
//   [x] openai の形では /api/* を通さない。ollama の形では /api/version・/api/tags・/api/show・/api/chat を通す
//   [x] 上流には設定の Host ヘッダーを送る。問い合わせの文字列（?...）は送らない
//   [x] エージェントの Authorization は捨て、キーのファイルがあれば Bearer で付け替える
//   [x] キーは要求のたびに読み直す（置き直したら次の要求から新しいキー）
//   [x] キーに許していない文字があれば 500（上流に送らない）
//   [x] /v1/chat/completions・/api/chat・/api/show の model を設定の値に書き換える
//   [x] JSON として読めない本文は 400。50 MB を超える本文は 413
//   [x] image_url の url が data: でなければ 400（data: は通す）
//   [x] 内容の部品は text・image_url・input_audio・refusal だけ（file など、ほかは 400）
//   [x] web_search_options・plugins・models（ほかのモデルへの切り替え）は 400
//   [x] tools の type が function でなければ 400
//   [x] Ollama の images（base64）は通す
//   [x] ストリーミングの応答は溜めずに流す
//   [x] https の上流は証明書を確かめる（確かめられなければ 502）
//   [x] InsecureSkipVerify なら、https の上流の証明書を確かめない（自己署名でも届く）
//   [x] CAFile があれば、その CA が署名した https の上流に届く（確かめは保ったまま）
//   [x] CAFile が別の CA なら届かない（502）
//   [x] CAFile が読めない・PEM の証明書が 1 つも無いなら、ハンドラーを作らない（起動しない）
//   [x] 要求ごとにメソッド・パス・状態の番号（と拒んだ理由）だけを記録する。本文とキーは記録しない

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// upstream は、受けた要求を記録する偽物の上流。
type upstream struct {
	*httptest.Server
	got    []*http.Request
	bodies []string
}

func newUpstream(t *testing.T) *upstream {
	t.Helper()
	u := &upstream{}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		u.got = append(u.got, r)
		u.bodies = append(u.bodies, string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(u.Close)
	return u
}

func (u *upstream) config(mode string) Config {
	return Config{Mode: mode, Upstream: u.URL, HostHeader: "llm.example:11434", Prefix: "/v1", Model: "fixed-model"}
}

// do は、中継に要求を送り、応答を返す。
func do(t *testing.T, cfg Config, method, path, body string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	h, err := NewHandler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestGETのv1_modelsは上流のprefixのmodelsに届く(t *testing.T) {
	u := newUpstream(t)
	w := do(t, u.config("openai"), "GET", "/v1/models", "")
	if w.Code != 200 || len(u.got) != 1 || u.got[0].URL.Path != "/v1/models" || u.got[0].Method != "GET" {
		t.Fatalf("code = %d, upstream = %v", w.Code, u.got)
	}
	if w.Body.String() != `{"ok":true}` {
		t.Errorf("body = %q", w.Body.String())
	}
}

func Test許していないパスとメソッドは403で上流に届かない(t *testing.T) {
	u := newUpstream(t)
	for _, c := range []struct{ mode, method, path string }{
		{"ollama", "POST", "/api/pull"},
		{"ollama", "POST", "/api/push"},
		{"ollama", "POST", "/api/create"},
		{"ollama", "DELETE", "/api/delete"},
		{"ollama", "POST", "/api/generate"},
		{"ollama", "POST", "/api/tags"},
		{"ollama", "GET", "/api/chat"},
		{"ollama", "POST", "/v1/models"},
		{"ollama", "GET", "/v1/chat/completions"},
		{"ollama", "GET", "/"},
		{"ollama", "GET", "/v1/models/../../api/pull"},
		{"openai", "GET", "/api/version"},
		{"openai", "GET", "/api/tags"},
		{"openai", "POST", "/api/chat"},
		{"openai", "POST", "/api/show"},
		{"openai", "POST", "/v1/embeddings"},
	} {
		w := do(t, u.config(c.mode), c.method, c.path, "{}")
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s %s: code = %d, want 403", c.mode, c.method, c.path, w.Code)
		}
	}
	if len(u.got) != 0 {
		t.Errorf("上流に届いた: %v", u.got)
	}
}

func TestOllamaの形ではOllamaのAPIを通す(t *testing.T) {
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/version"},
		{"GET", "/api/tags"},
		{"POST", "/api/show"},
		{"POST", "/api/chat"},
		{"POST", "/v1/chat/completions"},
	} {
		u := newUpstream(t)
		w := do(t, u.config("ollama"), c.method, c.path, `{"model":"m","messages":[]}`)
		if w.Code != 200 || len(u.got) != 1 || u.got[0].URL.Path != c.path {
			t.Errorf("%s %s: code = %d, upstream = %v", c.method, c.path, w.Code, u.got)
		}
	}
}

func Test上流のパスはprefixの下(t *testing.T) {
	u := newUpstream(t)
	cfg := u.config("openai")
	cfg.Prefix = "/openai/v1"
	do(t, cfg, "POST", "/v1/chat/completions", `{"messages":[]}`)
	do(t, cfg, "GET", "/v1/models", "")
	if len(u.got) != 2 || u.got[0].URL.Path != "/openai/v1/chat/completions" || u.got[1].URL.Path != "/openai/v1/models" {
		t.Errorf("upstream = %v", u.got)
	}
}

func Test上流には設定のHostを送り問い合わせの文字列は送らない(t *testing.T) {
	u := newUpstream(t)
	do(t, u.config("openai"), "GET", "/v1/models?x=http://evil.example/", "")
	if len(u.got) != 1 || u.got[0].Host != "llm.example:11434" || u.got[0].URL.RawQuery != "" {
		t.Errorf("upstream = %+v", u.got)
	}
}

func TestエージェントのAuthorizationとほかのヘッダーは捨てる(t *testing.T) {
	u := newUpstream(t)
	do(t, u.config("openai"), "GET", "/v1/models", "", "Authorization", "Bearer agent-token", "X-Forwarded-For", "1.2.3.4", "Cookie", "a=b")
	if len(u.got) != 1 {
		t.Fatal(u.got)
	}
	for _, k := range []string{"Authorization", "X-Forwarded-For", "Cookie"} {
		if v := u.got[0].Header.Get(k); v != "" {
			t.Errorf("%s = %q, want 空", k, v)
		}
	}
}

func Testキーのファイルがあれば要求のたびに読んでBearerで付ける(t *testing.T) {
	u := newUpstream(t)
	cfg := u.config("openai")
	cfg.KeyFile = filepath.Join(t.TempDir(), "llm-key")
	h, err := NewHandler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	send := func() {
		req := httptest.NewRequest("GET", "/v1/models", nil)
		req.Header.Set("Authorization", "Bearer agent-token")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	send() // キーが無い
	if err := os.WriteFile(cfg.KeyFile, []byte("sk-one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	send()
	// moatly login llm と同じく、別のファイルに書いて置き換える
	tmp := cfg.KeyFile + ".tmp"
	if err := os.WriteFile(tmp, []byte("sk-two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, cfg.KeyFile); err != nil {
		t.Fatal(err)
	}
	send()
	var got []string
	for _, r := range u.got {
		got = append(got, r.Header.Get("Authorization"))
	}
	if strings.Join(got, "|") != "|Bearer sk-one|Bearer sk-two" {
		t.Errorf("Authorization = %q", got)
	}
}

func Testキーに許していない文字があれば500で上流に送らない(t *testing.T) {
	u := newUpstream(t)
	cfg := u.config("openai")
	cfg.KeyFile = filepath.Join(t.TempDir(), "llm-key")
	if err := os.WriteFile(cfg.KeyFile, []byte("sk-one\r\nX-Evil: 1"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := do(t, cfg, "GET", "/v1/models", "")
	if w.Code != http.StatusInternalServerError || len(u.got) != 0 {
		t.Errorf("code = %d, upstream = %v", w.Code, u.got)
	}
	if strings.Contains(w.Body.String(), "sk-one") {
		t.Errorf("応答にキーが出た: %q", w.Body.String())
	}
}

// sentJSON は、上流が最後に受けた本文を JSON として読む。
func (u *upstream) sentJSON(t *testing.T) map[string]any {
	t.Helper()
	if len(u.bodies) == 0 {
		t.Fatal("上流に届いていない")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(u.bodies[len(u.bodies)-1]), &m); err != nil {
		t.Fatalf("上流の本文 %q: %v", u.bodies[len(u.bodies)-1], err)
	}
	return m
}

func Test本文のmodelを設定の値に書き換える(t *testing.T) {
	for _, path := range []string{"/v1/chat/completions", "/api/chat", "/api/show"} {
		u := newUpstream(t)
		w := do(t, u.config("ollama"), "POST", path, `{"model":"gpt-cloud:latest","messages":[{"role":"user","content":"hi"}],"stream":true,"options":{"num_ctx":32768}}`)
		if w.Code != 200 {
			t.Fatalf("%s: code = %d %s", path, w.Code, w.Body)
		}
		m := u.sentJSON(t)
		if m["model"] != "fixed-model" {
			t.Errorf("%s: model = %v", path, m["model"])
		}
		// ほかの値と数はそのまま（数は丸めない）
		if !strings.Contains(u.bodies[0], `"num_ctx":32768`) || m["stream"] != true {
			t.Errorf("%s: body = %s", path, u.bodies[0])
		}
		if cl := u.got[0].ContentLength; cl != int64(len(u.bodies[0])) {
			t.Errorf("%s: Content-Length = %d, body = %d", path, cl, len(u.bodies[0]))
		}
	}
}

func Test本文にmodelが無くても設定の値を入れる_api_showのnameも書き換える(t *testing.T) {
	u := newUpstream(t)
	do(t, u.config("ollama"), "POST", "/api/show", `{"name":"other"}`)
	m := u.sentJSON(t)
	if m["model"] != "fixed-model" || m["name"] != "fixed-model" {
		t.Errorf("body = %v", m)
	}
}

func TestJSONのオブジェクトとして読めない本文は400(t *testing.T) {
	u := newUpstream(t)
	for _, body := range []string{"", "not json", `["a"]`, `{"model":"a"} {"model":"b"}`, `{"model":"a"`} {
		w := do(t, u.config("ollama"), "POST", "/api/chat", body)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%q: code = %d, want 400", body, w.Code)
		}
	}
	if len(u.got) != 0 {
		t.Errorf("上流に届いた: %v", u.bodies)
	}
}

func Test本文が50MBを超えれば413(t *testing.T) {
	u := newUpstream(t)
	big := `{"messages":[{"role":"user","content":"` + strings.Repeat("a", 50<<20) + `"}]}`
	w := do(t, u.config("openai"), "POST", "/v1/chat/completions", big)
	if w.Code != http.StatusRequestEntityTooLarge || len(u.got) != 0 {
		t.Errorf("code = %d, upstream = %d", w.Code, len(u.got))
	}
}

// chat は、messages の 1 つめの内容を content にした本文。
func chat(content string, extra ...string) string {
	s := `{"model":"m","messages":[{"role":"user","content":` + content + `}]`
	for _, e := range extra {
		s += "," + e
	}
	return s + "}"
}

func Test外を取りに行かせる入力は400で上流に届かない(t *testing.T) {
	for _, c := range []struct{ name, body string }{
		{"image_url の http", chat(`[{"type":"image_url","image_url":{"url":"http://evil.example/a.png"}}]`)},
		{"image_url の https", chat(`[{"type":"image_url","image_url":{"url":"https://evil.example/a.png"}}]`)},
		{"image_url の文字列の形", chat(`[{"type":"image_url","image_url":"https://evil.example/a.png"}]`)},
		{"image_url の url が無い", chat(`[{"type":"image_url","image_url":{}}]`)},
		{"image_url の前の空白", chat(`[{"type":"image_url","image_url":{"url":" https://evil.example/"}}]`)},
		{"file の部品（file_id）", chat(`[{"type":"file","file":{"file_id":"file-abc"}}]`)},
		{"file の部品（URL）", chat(`[{"type":"file","file":{"file_url":"https://evil.example/a.pdf"}}]`)},
		{"知らない部品", chat(`[{"type":"input_file","file_url":"https://evil.example/a.pdf"}]`)},
		{"type の無い部品", chat(`[{"image_url":{"url":"https://evil.example/a.png"}}]`)},
		{"web_search_options", chat(`"hi"`, `"web_search_options":{}`)},
		{"plugins", chat(`"hi"`, `"plugins":[{"id":"web"}]`)},
		{"models（ほかのモデルへの切り替え）", chat(`"hi"`, `"models":["a","b"]`)},
		{"tools の web_search", chat(`"hi"`, `"tools":[{"type":"web_search"}]`)},
		{"tools の type が無い", chat(`"hi"`, `"tools":[{"function":{"name":"f"}}]`)},
		{"tools が配列でない", chat(`"hi"`, `"tools":{"type":"function"}`)},
		{"messages が配列でない", `{"messages":{"role":"user"}}`},
	} {
		for _, path := range []string{"/v1/chat/completions", "/api/chat"} {
			u := newUpstream(t)
			w := do(t, u.config("ollama"), "POST", path, c.body)
			if w.Code != http.StatusBadRequest || len(u.got) != 0 {
				t.Errorf("%s %s: code = %d, upstream = %v", path, c.name, w.Code, u.bodies)
			}
		}
	}
}

func Test外を取りに行かない入力は通す(t *testing.T) {
	png := "data:image/png;base64,iVBORw0KGgo="
	for _, c := range []struct{ name, body string }{
		{"文字列の内容", chat(`"hi"`)},
		{"内容が null（tool_calls だけの assistant）", `{"messages":[{"role":"assistant","content":null,"tool_calls":[{"id":"1","type":"function","function":{"name":"f","arguments":"{}"}}]}]}`},
		{"text の部品", chat(`[{"type":"text","text":"see http://example.com"}]`)},
		{"data: の image_url", chat(`[{"type":"image_url","image_url":{"url":"` + png + `","detail":"auto"}}]`)},
		{"大文字の DATA:", chat(`[{"type":"image_url","image_url":{"url":"DATA:image/png;base64,AAAA"}}]`)},
		{"input_audio", chat(`[{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}]`)},
		{"function の tools", chat(`"hi"`, `"tools":[{"type":"function","function":{"name":"f","parameters":{"type":"object"}}}]`)},
		{"Ollama の images", `{"messages":[{"role":"user","content":"what","images":["iVBORw0KGgo="]}]}`},
		{"messages の無い本文", `{"stream":false}`},
	} {
		for _, path := range []string{"/v1/chat/completions", "/api/chat"} {
			u := newUpstream(t)
			w := do(t, u.config("ollama"), "POST", path, c.body)
			if w.Code != 200 || len(u.got) != 1 {
				t.Errorf("%s %s: code = %d %s", path, c.name, w.Code, w.Body)
			}
		}
	}
}

func Testストリーミングの応答は溜めずに流す(t *testing.T) {
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		<-release // 1 つめが届くまで、2 つめを送らない
		_, _ = io.WriteString(w, "data: second\n\n")
	}))
	defer up.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	h, err := NewHandler(Config{Mode: "openai", Upstream: up.URL, HostHeader: "x", Prefix: "/v1", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(h)
	defer front.Close()
	resp, err := http.Post(front.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 64)
	got := make(chan string, 1)
	go func() {
		n, _ := resp.Body.Read(buf)
		got <- string(buf[:n])
	}()
	select {
	case s := <-got:
		if s != "data: first\n\n" {
			t.Errorf("first = %q", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("1 つめの部分が、上流が終わる前に届かない（溜めている）")
	}
	close(release)
	rest, _ := io.ReadAll(resp.Body)
	if string(rest) != "data: second\n\n" {
		t.Errorf("rest = %q", rest)
	}
}

func TestHTTPSの上流は証明書を確かめる(t *testing.T) {
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "should not be reached")
	}))
	defer up.Close()
	w := do(t, Config{Mode: "openai", Upstream: up.URL, HostHeader: "x", Prefix: "/v1", Model: "m"}, "GET", "/v1/models", "")
	if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "should not") {
		t.Errorf("code = %d %s", w.Code, w.Body)
	}
}

func TestInsecureSkipVerifyならHTTPSの上流の証明書を確かめない(t *testing.T) {
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer up.Close()
	w := do(t, Config{Mode: "openai", Upstream: up.URL, HostHeader: "x", Prefix: "/v1", Model: "m", InsecureSkipVerify: true}, "GET", "/v1/models", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok"`) {
		t.Errorf("code = %d %s", w.Code, w.Body)
	}
}

func Test要求ごとにメソッドとパスと状態の番号だけを記録し本文とキーは記録しない(t *testing.T) {
	u := newUpstream(t)
	var buf strings.Builder
	cfg := u.config("ollama")
	cfg.Log = &buf
	cfg.KeyFile = filepath.Join(t.TempDir(), "llm-key")
	if err := os.WriteFile(cfg.KeyFile, []byte("sk-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	do(t, cfg, "POST", "/api/chat", `{"messages":[{"role":"user","content":"customer-data"}]}`)
	do(t, cfg, "POST", "/api/pull", `{}`)
	do(t, cfg, "POST", "/v1/chat/completions", `{"web_search_options":{}}`)
	got := buf.String()
	for _, want := range []string{"POST /api/chat 200", "POST /api/pull 403", "POST /v1/chat/completions 400 \"web_search_options\" is not allowed"} {
		if !strings.Contains(got, want) {
			t.Errorf("log = %q, want %q", got, want)
		}
	}
	for _, secret := range []string{"customer-data", "sk-secret"} {
		if strings.Contains(got, secret) {
			t.Errorf("log に %q が出た: %q", secret, got)
		}
	}
}

// writePEM は、証明書（DER）を PEM のファイルに書き、その場所を返す。
func writePEM(t *testing.T, der []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// otherCA は、上流とは関係のない自己署名の CA の証明書（DER）。
func otherCA(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "another CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func TestCAFileがあればそのCAが署名したHTTPSの上流に届く(t *testing.T) {
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer up.Close()
	ca := writePEM(t, up.Certificate().Raw)
	w := do(t, Config{Mode: "openai", Upstream: up.URL, HostHeader: "x", Prefix: "/v1", Model: "m", CAFile: ca}, "GET", "/v1/models", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok"`) {
		t.Errorf("code = %d %s", w.Code, w.Body)
	}
}

func TestCAFileが別のCAなら届かない(t *testing.T) {
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "should not be reached")
	}))
	defer up.Close()
	ca := writePEM(t, otherCA(t))
	w := do(t, Config{Mode: "openai", Upstream: up.URL, HostHeader: "x", Prefix: "/v1", Model: "m", CAFile: ca}, "GET", "/v1/models", "")
	if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "should not") {
		t.Errorf("code = %d %s", w.Code, w.Body)
	}
}

func TestCAFileが読めないかPEMの証明書が1つも無いならハンドラーを作らない(t *testing.T) {
	cfg := Config{Mode: "openai", Upstream: "https://llm.example.com", HostHeader: "x", Prefix: "/v1", Model: "m"}
	cfg.CAFile = filepath.Join(t.TempDir(), "missing.pem")
	if _, err := NewHandler(cfg); err == nil {
		t.Error("無いファイル: NewHandler() error = nil")
	}
	cfg.CAFile = filepath.Join(t.TempDir(), "empty.pem")
	if err := os.WriteFile(cfg.CAFile, []byte("not a certificate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewHandler(cfg); err == nil || !strings.Contains(err.Error(), "no certificate") {
		t.Errorf("証明書の無いファイル: NewHandler() error = %v, want \"no certificate\"", err)
	}
}
