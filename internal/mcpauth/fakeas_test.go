package mcpauth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"golang.org/x/oauth2"
)

// fakeAS は、偽の MCP（/mcp）と、その認可サーバー（/as）を 1 つのサーバーで演じる。
type fakeAS struct {
	srv        *httptest.Server
	mu         sync.Mutex
	registered int
	authorize  url.Values // 最後の認可の要求
	token      url.Values // 最後のトークンの要求
	challenge  string     // 認可の要求の code_challenge
	header     string     // 401 の WWW-Authenticate（空なら resource_metadata を付ける）
	noAuth     bool       // MCP が 401 を返さない
	deny       bool       // 認可で error を返す
	cimd       bool       // client_id_metadata_document_supported を出す
	regStatus  int        // 登録の口が返す状態（0 なら 201）
}

func newFakeAS(t *testing.T) *fakeAS {
	f := &fakeAS{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAS) URL() string { return f.srv.URL }

func (f *fakeAS) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.srv.URL
	js := func(v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
	switch r.URL.Path {
	case "/mcp":
		if f.noAuth || r.Header.Get("Authorization") == "Bearer at-1" {
			js(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{}})
			return
		}
		h := f.header
		if h == "" {
			h = fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource/mcp", scope="tools:read offline_access"`, u)
		}
		w.Header().Set("WWW-Authenticate", h)
		w.WriteHeader(401)
	case "/.well-known/oauth-protected-resource/mcp":
		js(map[string]any{"resource": u + "/mcp", "authorization_servers": []string{u + "/as"}})
	case "/.well-known/oauth-authorization-server/as":
		js(map[string]any{"issuer": u + "/as", "authorization_endpoint": u + "/as/auth", "token_endpoint": u + "/as/token",
			"registration_endpoint": u + "/as/register", "code_challenge_methods_supported": []string{"S256"},
			"client_id_metadata_document_supported": f.cimd})
	case "/as/register":
		f.registered++
		if f.regStatus != 0 {
			w.WriteHeader(f.regStatus)
			js(map[string]any{"error": "access_denied", "error_description": "registration is closed"})
			return
		}
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		w.WriteHeader(201)
		js(map[string]any{"client_id": fmt.Sprintf("cid-%d", f.registered), "redirect_uris": m["redirect_uris"]})
	case "/as/auth":
		f.authorize = r.URL.Query()
		f.challenge = f.authorize.Get("code_challenge")
		q := url.Values{"state": {f.authorize.Get("state")}}
		if f.deny {
			q.Set("error", "access_denied")
		} else {
			q.Set("code", "code-1")
		}
		http.Redirect(w, r, f.authorize.Get("redirect_uri")+"?"+q.Encode(), http.StatusFound)
	case "/as/token":
		r.ParseForm()
		f.token = r.PostForm
		if oauth2.S256ChallengeFromVerifier(r.PostForm.Get("code_verifier")) != f.challenge || r.PostForm.Get("code") != "code-1" {
			w.WriteHeader(400)
			js(map[string]any{"error": "invalid_grant"})
			return
		}
		js(map[string]any{"access_token": "at-1", "token_type": "Bearer", "expires_in": 600, "refresh_token": "rt-1"})
	default:
		http.NotFound(w, r)
	}
}

// browser は、人がブラウザでサインインしたのと同じこと（認可の URL を開き、リダイレクトをたどる）をする。
func browser(opened *string) func(string) error {
	return func(u string) error {
		*opened = u
		go func() {
			resp, err := http.Get(u) // 認可の口 → 127.0.0.1 のコールバック
			if err == nil {
				resp.Body.Close()
			}
		}()
		return nil
	}
}

func hasAll(s string, subs ...string) bool {
	for _, x := range subs {
		if !strings.Contains(s, x) {
			return false
		}
	}
	return true
}
