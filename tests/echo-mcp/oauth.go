package main

// -oauth を付けると、echo-mcp は MCP の OAuth（MCP の仕様の Authorization）の偽の認可サーバーも演じる。
//   - Protected Resource Metadata: /.well-known/oauth-protected-resource<パス>
//   - 認可サーバーのメタデータ: /.well-known/oauth-authorization-server（issuer は http://<Host>）
//   - Dynamic Client Registration: /register
//   - 認可: /authorize（人の承認の代わりに、すぐ code を付けてリダイレクトの URI へ返す。PKCE S256 の challenge を覚える）
//   - トークン: /token（authorization_code と refresh_token。リフレッシュトークンは毎回置き換わり、古いものは断る）
// MCP の口は、期限内のアクセストークンが無ければ 401 と WWW-Authenticate（resource_metadata）を返す。
// トークンは <-token-prefix>-at-<n>・<-token-prefix>-rt-<n>（柵の中に無いことを、この印で探す）。期限は -expires 秒。
// -cimd を付けると、Client ID Metadata Document だけを受ける（client_id_metadata_document_supported を出し、
// 登録の口は 403。認可とトークンの client_id は -cimd の値でなければ断る。文書は取りに行かず、client_id を照合するだけ）。

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type oauthServer struct {
	mu       sync.Mutex
	cimd     string          // 受ける client_id（空なら DCR だけ）
	clients  map[string]bool // 登録したクライアント（DCR）
	prefix   string
	expires  time.Duration
	n        int
	access   map[string]time.Time // アクセストークン → 期限
	refresh  map[string]bool      // 使えるリフレッシュトークン
	codes    map[string]string    // code → code_challenge
	resource map[string]string    // code → resource
}

func newOAuth(prefix string, expires time.Duration, cimd string) *oauthServer {
	return &oauthServer{prefix: prefix, expires: expires, cimd: cimd, clients: map[string]bool{}, access: map[string]time.Time{},
		refresh: map[string]bool{}, codes: map[string]string{}, resource: map[string]string{}}
}

// knownClient は、client_id を受けるか（-cimd なら、その値だけ。そうでなければ登録したもの）。
func (o *oauthServer) knownClient(id string) bool {
	if o.cimd != "" {
		return id == o.cimd
	}
	return o.clients[id]
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// authorized は、r に期限内のアクセストークンがあるか。
func (o *oauthServer) authorized(r *http.Request) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	exp, known := o.access[tok]
	return ok && known && time.Now().Before(exp)
}

// serve は、OAuth の口を受け持つ（受け持たないパスなら false）。
func (o *oauthServer) serve(w http.ResponseWriter, r *http.Request) bool {
	base := "http://" + r.Host
	switch r.URL.Path {
	case "/.well-known/oauth-protected-resource" + path:
		writeJSON(w, 200, map[string]any{"resource": base + path, "authorization_servers": []string{base}, "scopes_supported": []string{"echo:read", "offline_access"}})
	case "/.well-known/oauth-authorization-server":
		writeJSON(w, 200, map[string]any{"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token",
			"registration_endpoint": base + "/register", "code_challenge_methods_supported": []string{"S256"},
			"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
			"client_id_metadata_document_supported": o.cimd != ""})
	case "/register":
		if o.cimd != "" {
			writeJSON(w, 403, map[string]any{"error": "access_denied", "error_description": "registration is closed"})
			return true
		}
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		o.mu.Lock()
		o.n++
		id := fmt.Sprintf("client-%d", o.n)
		o.clients[id] = true
		o.mu.Unlock()
		writeJSON(w, 201, map[string]any{"client_id": id, "redirect_uris": m["redirect_uris"], "token_endpoint_auth_method": "none"})
	case "/authorize":
		q := r.URL.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("resource") == "" {
			http.Error(w, "echo-mcp: PKCE S256 and resource are required", 400)
			return true
		}
		o.mu.Lock()
		if !o.knownClient(q.Get("client_id")) || !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") {
			o.mu.Unlock()
			http.Error(w, "echo-mcp: unknown client_id or redirect_uri", 400)
			return true
		}
		o.n++
		code := fmt.Sprintf("code-%d", o.n)
		o.codes[code] = q.Get("code_challenge")
		o.resource[code] = q.Get("resource")
		o.mu.Unlock()
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
	case "/token":
		r.ParseForm()
		o.token(w, r.PostForm)
	default:
		return false
	}
	return true
}

func (o *oauthServer) token(w http.ResponseWriter, f url.Values) {
	o.mu.Lock()
	defer o.mu.Unlock()
	bad := func(msg string) {
		writeJSON(w, 400, map[string]any{"error": "invalid_grant", "error_description": msg})
	}
	if f.Get("resource") == "" {
		bad("resource is required")
		return
	}
	if !o.knownClient(f.Get("client_id")) {
		writeJSON(w, 401, map[string]any{"error": "invalid_client"})
		return
	}
	switch f.Get("grant_type") {
	case "authorization_code":
		ch, ok := o.codes[f.Get("code")]
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != ch || o.resource[f.Get("code")] != f.Get("resource") {
			bad("wrong code or code_verifier")
			return
		}
		delete(o.codes, f.Get("code"))
	case "refresh_token":
		if !o.refresh[f.Get("refresh_token")] {
			bad("unknown or used refresh token")
			return
		}
		delete(o.refresh, f.Get("refresh_token")) // 置き換わる（古いものは 2 度使えない）
	default:
		bad("unsupported grant_type")
		return
	}
	o.n++
	at, rt := fmt.Sprintf("%s-at-%d", o.prefix, o.n), fmt.Sprintf("%s-rt-%d", o.prefix, o.n)
	o.access[at] = time.Now().Add(o.expires)
	o.refresh[rt] = true
	writeJSON(w, 200, map[string]any{"access_token": at, "token_type": "Bearer", "expires_in": int(o.expires.Seconds()), "refresh_token": rt})
}
