package cli

// テストリスト（W42: moatly mcp login・add の OAuth）
//   [x] login（--token なし）: 端末でなければ断る（サインインを始めない）
//   [x] login（--token なし）: URL ごとの置き場所でブラウザのサインインを行い、結果を言う
//   [x] login（--token なし）: サインインを求めないサーバーなら、そう言い --token を案内する
//   [x] login --token: OAuth の状態を消す（moatly が固定のトークンを書き換えない）
//   [x] add: MCP が 401 と resource_metadata を返せば、そのままサインインする
//   [x] add: 401 でも resource_metadata が無ければ、--token を案内する（サインインしない）
//   [x] add: サインインを求めなければ、今までどおり
//   [x] add: 届かなければ、足したうえで、あとで login するよう言う
//   [x] add: サインインに失敗しても足したものは残し、moatly mcp login を案内する
//   [x] remove: OAuth の状態も消す
//   [x] list: サインイン済みなら oauth と期限の目安

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
	"github.com/tsubasaxZZZ/moatly/internal/mcpauth"
)

// fakeAuth は、MCP のサーバーへの問い合わせとブラウザでのサインインの偽物。
type fakeAuth struct {
	challenge mcpauth.Challenge401
	probeErr  error
	signInErr error
	signedIn  []string
	stores    []mcpauth.Store
	expires   time.Time // サインインで保存する期限
}

func (f *fakeAuth) Probe(url string) (mcpauth.Challenge401, error) { return f.challenge, f.probeErr }

func (f *fakeAuth) SignIn(url string, s mcpauth.Store) error {
	f.signedIn = append(f.signedIn, url)
	f.stores = append(f.stores, s)
	if f.signInErr != nil {
		return f.signInErr
	}
	if err := s.Save(mcpauth.State{URL: url, RefreshToken: "rt", IssuedAt: day0, ExpiresAt: f.expires}); err != nil {
		return err
	}
	return s.WriteAccessToken("at")
}

var day0 = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

func oauthHost(t *testing.T, term *fakeTerminal, f *fakeAuth) (SecretHost, *strings.Builder) {
	h, out := loginHost(t, term)
	h.MCPAuth = f
	h.Now = func() time.Time { return day0 }
	return h, out
}

const docsURL = "https://mcp.example/mcp"

func addDocs(t *testing.T, h SecretHost, out *strings.Builder) {
	t.Helper()
	saved := h.MCPAuth
	h.MCPAuth = nil
	if err := MCPAdd(h, "docs", docsURL, ""); err != nil {
		t.Fatal(err)
	}
	h.MCPAuth = saved
	out.Reset()
}

func TestMCPLogin_tokenが無く端末でなければサインインを始めない(t *testing.T) {
	f := &fakeAuth{}
	h, out := oauthHost(t, &fakeTerminal{tty: false}, f)
	if err := MCPLogin(h, "docs", false, ""); !errors.Is(err, ErrReported) {
		t.Fatalf("err = %v", err)
	}
	if !strings.HasPrefix(out.String(), "error: moatly mcp login must be run by a person in a terminal\n") || len(f.signedIn) != 0 {
		t.Errorf("out = %q, signedIn = %v", out, f.signedIn)
	}
}

func TestMCPLogin_tokenが無ければURLごとの置き場所でブラウザのサインインを行う(t *testing.T) {
	f := &fakeAuth{expires: day0.Add(time.Hour)}
	h, out := oauthHost(t, tty(), f)
	addDocs(t, h, out)
	if err := MCPLogin(h, "docs", false, ""); err != nil {
		t.Fatal(err)
	}
	data := launch.DataDir(h.Getenv, h.Home)
	if len(f.stores) != 1 || f.signedIn[0] != docsURL || f.stores[0] != launch.MCPOAuthStore(data, docsURL) {
		t.Fatalf("signed in %v with %v", f.signedIn, f.stores)
	}
	want := "Signed in to the MCP server docs (" + docsURL + ").\n" +
		"moatly renews the access token while it runs. Only the relay for docs reads the access token; the refresh token stays on this machine, outside every container.\n"
	if out.String() != want {
		t.Errorf("out = %q\nwant %q", out, want)
	}
}

func TestMCPLogin_サインインを求めないサーバーならそう言いtokenを案内する(t *testing.T) {
	f := &fakeAuth{signInErr: mcpauth.ErrNoSignIn}
	h, out := oauthHost(t, tty(), f)
	addDocs(t, h, out)
	err := MCPLogin(h, "docs", false, "")
	if err == nil || !strings.Contains(err.Error(), "does not ask for a sign-in") || !strings.Contains(err.Error(), "moatly mcp login docs --token") {
		t.Errorf("err = %v", err)
	}
}

func TestMCPLogin_tokenで固定のトークンを置けばOAuthの状態を消す(t *testing.T) {
	f := &fakeAuth{}
	term := tty()
	h, out := oauthHost(t, term, f)
	addDocs(t, h, out)
	if err := MCPLogin(h, "docs", false, ""); err != nil {
		t.Fatal(err)
	}
	term.lines, term.hidden = []string{"y\n"}, "fixed"
	if err := MCPLogin(h, "docs", true, ""); err != nil {
		t.Fatal(err)
	}
	s := launch.MCPOAuthStore(launch.DataDir(h.Getenv, h.Home), docsURL)
	if _, err := os.Stat(s.StateFile()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("OAuth state remains: %v", err)
	}
	if b, _ := os.ReadFile(s.TokenFile); string(b) != "fixed" {
		t.Errorf("token = %q", b)
	}
}

func TestMCPAdd_MCPが401とresourceMetadataを返せばそのままサインインする(t *testing.T) {
	f := &fakeAuth{challenge: mcpauth.Challenge401{ResourceMetadata: "https://mcp.example/.well-known/oauth-protected-resource"}}
	h, out := oauthHost(t, tty(), f)
	if err := MCPAdd(h, "docs", docsURL, ""); err != nil {
		t.Fatal(err)
	}
	if len(f.signedIn) != 1 {
		t.Fatalf("signedIn = %v", f.signedIn)
	}
	if !strings.Contains(out.String(), "The MCP server asks for a sign-in (OAuth).") || !strings.Contains(out.String(), "Signed in to the MCP server docs") ||
		strings.Contains(out.String(), "--token") {
		t.Errorf("out = %q", out)
	}
}

func TestMCPAdd_401でもresourceMetadataが無ければtokenを案内しサインインしない(t *testing.T) {
	f := &fakeAuth{}
	h, out := oauthHost(t, tty(), f)
	if err := MCPAdd(h, "docs", docsURL, ""); err != nil {
		t.Fatal(err)
	}
	if len(f.signedIn) != 0 || !strings.Contains(out.String(), "The MCP server asks for a token. Save it with: moatly mcp login docs --token\n") {
		t.Errorf("signedIn = %v out = %q", f.signedIn, out)
	}
}

func TestMCPAdd_サインインを求めなければ今までどおり(t *testing.T) {
	f := &fakeAuth{probeErr: mcpauth.ErrNoSignIn}
	h, out := oauthHost(t, tty(), f)
	if err := MCPAdd(h, "docs", docsURL, ""); err != nil {
		t.Fatal(err)
	}
	if len(f.signedIn) != 0 || !strings.HasSuffix(out.String(), "If it needs a token, save it with: moatly mcp login docs --token\n") {
		t.Errorf("signedIn = %v out = %q", f.signedIn, out)
	}
}

func TestMCPAdd_届かなければ足したうえであとでloginするよう言う(t *testing.T) {
	f := &fakeAuth{probeErr: errors.New("dial tcp: connection refused")}
	h, out := oauthHost(t, tty(), f)
	if err := MCPAdd(h, "docs", docsURL, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Could not reach "+docsURL+" (dial tcp: connection refused).") ||
		!strings.Contains(out.String(), "moatly mcp login docs") {
		t.Errorf("out = %q", out)
	}
}

func TestMCPAdd_サインインに失敗しても足したものは残しloginを案内する(t *testing.T) {
	f := &fakeAuth{challenge: mcpauth.Challenge401{ResourceMetadata: "https://x/prm"}, signInErr: mcpauth.ErrTimedOut}
	h, _ := oauthHost(t, tty(), f)
	err := MCPAdd(h, "docs", docsURL, "")
	if err == nil || !strings.Contains(err.Error(), "timed out") || !strings.Contains(err.Error(), "moatly mcp login docs") {
		t.Errorf("err = %v", err)
	}
	if _, ferr := h.findMCP("docs", ""); ferr != nil {
		t.Errorf("the server was not kept: %v", ferr)
	}
}

func TestMCPRemove_OAuthの状態も消す(t *testing.T) {
	f := &fakeAuth{}
	h, out := oauthHost(t, tty(), f)
	addDocs(t, h, out)
	if err := MCPLogin(h, "docs", false, ""); err != nil {
		t.Fatal(err)
	}
	if err := MCPRemove(h, "docs", ""); err != nil {
		t.Fatal(err)
	}
	s := launch.MCPOAuthStore(launch.DataDir(h.Getenv, h.Home), docsURL)
	if _, err := os.Stat(s.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("OAuth state folder remains: %v", err)
	}
	if !strings.Contains(out.String(), "Removed its sign-in.") {
		t.Errorf("out = %q", out)
	}
}

func TestMCPList_サインイン済みならoauthと期限の目安(t *testing.T) {
	f := &fakeAuth{expires: day0.Add(42 * time.Minute)}
	h, out := oauthHost(t, tty(), f)
	addDocs(t, h, out)
	if err := MCPLogin(h, "docs", false, ""); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := MCPList(h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "oauth (access token expires in 42m)") {
		t.Errorf("out = %q", out)
	}
}
