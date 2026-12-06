package launch

// テストリスト（W42: MCP の OAuth の起動の側）
//   [x] MCPOAuthStore: 状態は <data>/mcp-oauth/<hash>/（中継にマウントするフォルダの外）、アクセストークンは MCPTokenPath
//   [x] MCPAuthStatus: サインインしていなければ今までどおり（none・token）
//   [x] MCPAuthStatus: サインイン済みなら oauth と期限の目安。期限切れでリフレッシュトークンがあれば次の起動で更新、無ければ login の案内
//   [x] MCPAuthStatus: 状態のファイルの権限が広い・ふつうのファイルでなければ使えない
//   [x] Run: 起動の前に、期限の半分を過ぎたアクセストークンを更新する
//   [x] Run: 更新に失敗しても起動は止めず、moatly mcp login <名前> を案内する
//   [x] Run: エージェントが動いているあいだ、期限の半分で更新する
//   [x] Run: 後ろの中継にマウントするのはトークンのフォルダだけ（mcp-oauth は誰にもマウントしない）

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/mcpauth"
)

const oauthURL = "https://mcp.example.com/mcp"

func TestMCPOAuthStore_状態は中継にマウントするフォルダの外でアクセストークンはトークンのファイル(t *testing.T) {
	s := MCPOAuthStore("/d", oauthURL)
	h := MCPHash(oauthURL)
	if s.Dir != "/d/mcp-oauth/"+h || s.TokenFile != MCPTokenPath("/d", oauthURL) {
		t.Errorf("store = %+v", s)
	}
	if strings.HasPrefix(s.Dir, MCPTokenDir("/d", oauthURL)) {
		t.Error("the state is inside the folder mounted into the relay")
	}
}

var now0 = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func signedIn(t *testing.T, data string, st mcpauth.State) {
	t.Helper()
	s := MCPOAuthStore(data, oauthURL)
	if err := s.Save(st); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAccessToken("at"); err != nil {
		t.Fatal(err)
	}
}

func TestMCPAuthStatus_サインインしていなければトークンの有無(t *testing.T) {
	data := t.TempDir()
	if got, ok := MCPAuthStatus(os.Lstat, data, oauthURL, "docs", now0); got != "none" || !ok {
		t.Errorf("got %q %v", got, ok)
	}
}

func TestMCPAuthStatus_サインイン済みならoauthと期限の目安(t *testing.T) {
	cases := []struct {
		st   mcpauth.State
		want string
		bad  bool // 人がサインインし直す必要がある
	}{
		{mcpauth.State{RefreshToken: "rt", IssuedAt: now0, ExpiresAt: now0.Add(9*time.Minute + 20*time.Second)}, "oauth (access token expires in 9m)", false},
		{mcpauth.State{RefreshToken: "rt", IssuedAt: now0, ExpiresAt: now0.Add(2*time.Hour + 5*time.Minute)}, "oauth (access token expires in 2h5m)", false},
		{mcpauth.State{RefreshToken: "rt", IssuedAt: now0}, "oauth (signed in)", false},
		{mcpauth.State{RefreshToken: "rt", IssuedAt: now0.Add(-time.Hour), ExpiresAt: now0.Add(-time.Minute)}, "oauth (access token expired; moatly renews it at the next start)", false},
		{mcpauth.State{IssuedAt: now0.Add(-time.Hour), ExpiresAt: now0.Add(-time.Minute)}, "oauth (sign-in expired; run moatly mcp login docs)", true},
	}
	for _, c := range cases {
		data := t.TempDir()
		signedIn(t, data, c.st)
		if got, ok := MCPAuthStatus(os.Lstat, data, oauthURL, "docs", now0); got != c.want || ok == c.bad {
			t.Errorf("got %q %v, want %q %v", got, ok, c.want, !c.bad)
		}
	}
}

func TestMCPAuthStatus_状態のファイルが広ければ使えない(t *testing.T) {
	data := t.TempDir()
	signedIn(t, data, mcpauth.State{RefreshToken: "rt", IssuedAt: now0})
	p := MCPOAuthStore(data, oauthURL).StateFile()
	os.Chmod(p, 0o644)
	got, ok := MCPAuthStatus(os.Lstat, data, oauthURL, "docs", now0)
	if ok || !strings.Contains(got, "chmod 600 "+p) {
		t.Errorf("got %q %v", got, ok)
	}
	os.Remove(p)
	os.Symlink(filepath.Join(data, "x"), p)
	if got, ok := MCPAuthStatus(os.Lstat, data, oauthURL, "docs", now0); ok || !strings.Contains(got, "not a regular file") {
		t.Errorf("got %q %v", got, ok)
	}
}

// tokenEndpoint は、呼ばれるたびに at-new-<n> を返す偽のトークンの口（fail なら invalid_grant）。
func tokenEndpoint(t *testing.T, fail bool) (*httptest.Server, *atomic.Int32) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := n.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if fail {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		fmt.Fprintf(w, `{"access_token":"at-new-%d","token_type":"Bearer","expires_in":600}`, k)
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

// signedInHost は、testMCPURL にサインイン済み（受け取った時刻 issued、期限 600 秒）の mcpHost。
func signedInHost(t *testing.T, tokenURL string, issued time.Time) (*testHost, mcpauth.Store) {
	h := mcpHost(t)
	s := MCPOAuthStore(DataDir(func(string) string { return "" }, h.home), testMCPURL)
	if err := s.Save(mcpauth.State{URL: testMCPURL, Resource: testMCPURL, TokenEndpoint: tokenURL, Client: mcpauth.Client{ID: "cid"},
		RefreshToken: "rt", IssuedAt: issued, ExpiresAt: issued.Add(600 * time.Second)}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAccessToken("at-old"); err != nil {
		t.Fatal(err)
	}
	return h, s
}

func token(t *testing.T, s mcpauth.Store) string {
	b, _ := os.ReadFile(s.TokenFile)
	return strings.TrimSpace(string(b))
}

func TestRun_起動の前に期限の半分を過ぎたアクセストークンを更新する(t *testing.T) {
	srv, _ := tokenEndpoint(t, false)
	h, s := signedInHost(t, srv.URL, day0.Add(-6*time.Minute))
	var atExec string
	h.onExec = func() { atExec = token(t, s) }
	h.mustRun(Options{})
	if atExec != "at-new-1" {
		t.Errorf("token when the agent started = %q", atExec)
	}
}

func TestRun_更新に失敗しても起動しmoatly_mcp_loginを案内する(t *testing.T) {
	srv, _ := tokenEndpoint(t, true)
	h, s := signedInHost(t, srv.URL, day0.Add(-6*time.Minute))
	h.mustRun(Options{})
	if !strings.Contains(h.stderr.String(), "moatly mcp login docs") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
	if token(t, s) != "at-old" {
		t.Errorf("token = %q", token(t, s))
	}
}

func TestRun_エージェントが動いているあいだ期限の半分で更新する(t *testing.T) {
	srv, _ := tokenEndpoint(t, false)
	h, s := signedInHost(t, srv.URL, day0)
	var now atomic.Int64
	now.Store(day0.UnixNano())
	host := h.host()
	host.Now = func() time.Time { return time.Unix(0, now.Load()).UTC() }
	host.RenewEvery = 5 * time.Millisecond
	var before, during string
	host.Exec = func(string, []string) (int, error) {
		before = token(t, s)
		now.Store(day0.Add(6 * time.Minute).UnixNano())
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) && token(t, s) == "at-old" {
			time.Sleep(5 * time.Millisecond)
		}
		during = token(t, s)
		return 0, nil
	}
	if err := Run(Options{}, host); err != nil {
		t.Fatal(err)
	}
	if before != "at-old" || during != "at-new-1" {
		t.Errorf("before = %q, during = %q", before, during)
	}
}

func TestRun_OAuthの状態のフォルダはどのコンテナにもマウントしない(t *testing.T) {
	srv, _ := tokenEndpoint(t, false)
	h, _ := signedInHost(t, srv.URL, day0)
	args := h.mustRun(Options{})
	for _, call := range append(h.fake.calls, args) {
		if strings.Contains(strings.Join(call, " "), "mcp-oauth") {
			t.Errorf("mounted the OAuth state: %q", call)
		}
	}
}
