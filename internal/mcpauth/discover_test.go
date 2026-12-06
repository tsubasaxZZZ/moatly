package mcpauth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

func TestWWWAuthenticateのBearerからresource_metadataとscopeを取り出す(t *testing.T) {
	c := ParseChallenge(`Bearer realm="x", resource_metadata="https://mcp.example.com/.well-known/oauth-protected-resource/mcp", scope="rhcw:read offline_access"`)
	if c.ResourceMetadata != "https://mcp.example.com/.well-known/oauth-protected-resource/mcp" {
		t.Errorf("ResourceMetadata = %q", c.ResourceMetadata)
	}
	if c.Scope != "rhcw:read offline_access" {
		t.Errorf("Scope = %q", c.Scope)
	}
}

func TestWWWAuthenticateがBearerでなければ何も取り出さない(t *testing.T) {
	c := ParseChallenge(`Basic realm="x", resource_metadata="https://a/b"`)
	if c != (Challenge401{}) {
		t.Errorf("got %+v, want empty", c)
	}
}

// serveJSON は、パスごとに JSON を返す偽のサーバー（{URL} はサーバーの URL に置き換える）。
func serveJSON(t *testing.T, docs map[string]string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d, ok := docs[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, strings.ReplaceAll(d, "{URL}", srv.URL))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestResourceMetadataのURLからProtectedResourceMetadataを読む(t *testing.T) {
	srv := serveJSON(t, map[string]string{
		"/prm": `{"resource":"{URL}/mcp","authorization_servers":["{URL}/as"],"scopes_supported":["a","b"]}`,
	})
	got, err := FindResource(context.Background(), srv.Client(), srv.URL+"/mcp", Challenge401{ResourceMetadata: srv.URL + "/prm"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Resource != srv.URL+"/mcp" || len(got.AuthorizationServers) != 1 || got.AuthorizationServers[0] != srv.URL+"/as" || strings.Join(got.ScopesSupported, " ") != "a b" {
		t.Errorf("got %+v", got)
	}
}

func TestResourceMetadataが無ければパスを挟んだwellKnownを読む(t *testing.T) {
	srv := serveJSON(t, map[string]string{
		"/.well-known/oauth-protected-resource/mcp": `{"resource":"{URL}/mcp","authorization_servers":["{URL}/as"]}`,
		"/.well-known/oauth-protected-resource":     `{"resource":"{URL}","authorization_servers":["{URL}/wrong"]}`,
	})
	got, err := FindResource(context.Background(), srv.Client(), srv.URL+"/mcp", Challenge401{})
	if err != nil {
		t.Fatal(err)
	}
	if got.AuthorizationServers[0] != srv.URL+"/as" {
		t.Errorf("got %+v", got)
	}
}

func Testパスを挟んだwellKnownが無ければ根のwellKnownを読む(t *testing.T) {
	srv := serveJSON(t, map[string]string{
		"/.well-known/oauth-protected-resource": `{"resource":"{URL}","authorization_servers":["{URL}/as"]}`,
	})
	got, err := FindResource(context.Background(), srv.Client(), srv.URL+"/mcp", Challenge401{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Resource != srv.URL {
		t.Errorf("got %+v", got)
	}
}

func TestProtectedResourceMetadataのresourceがMCPのURLと合わなければ断る(t *testing.T) {
	for _, res := range []string{"https://other.example.com/mcp", "{URL}/other", "{URL}/mcpx"} {
		srv := serveJSON(t, map[string]string{
			"/prm": `{"resource":"` + res + `","authorization_servers":["{URL}/as"]}`,
		})
		_, err := FindResource(context.Background(), srv.Client(), srv.URL+"/mcp", Challenge401{ResourceMetadata: srv.URL + "/prm"})
		if err == nil || !strings.Contains(err.Error(), "got metadata resource") { // oauthex の文言
			t.Errorf("resource %s: err = %v, want got metadata resource", res, err)
		}
	}
}

func TestProtectedResourceMetadataに認可サーバーが無ければ断る(t *testing.T) {
	srv := serveJSON(t, map[string]string{"/prm": `{"resource":"{URL}/mcp"}`})
	_, err := FindResource(context.Background(), srv.Client(), srv.URL+"/mcp", Challenge401{ResourceMetadata: srv.URL + "/prm"})
	if err == nil || !strings.Contains(err.Error(), "authorization server") {
		t.Errorf("err = %v", err)
	}
}

const asDoc = `{"issuer":"{URL}{ISS}","authorization_endpoint":"{URL}/auth","token_endpoint":"{URL}/token","registration_endpoint":"{URL}/register","code_challenge_methods_supported":["plain","S256"]}`

func asServer(t *testing.T, path, iss, doc string) *httptest.Server {
	return serveJSON(t, map[string]string{path: strings.ReplaceAll(doc, "{ISS}", iss)})
}

func Test認可サーバーのメタデータをパス付きのissuerでも見つける(t *testing.T) {
	for _, p := range []string{
		"/.well-known/oauth-authorization-server/realms/x",
		"/.well-known/openid-configuration/realms/x",
		"/realms/x/.well-known/openid-configuration",
	} {
		srv := asServer(t, p, "/realms/x", asDoc)
		got, err := FindAuthServer(context.Background(), srv.Client(), srv.URL+"/realms/x")
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if got.TokenEndpoint != srv.URL+"/token" || got.AuthorizationEndpoint != srv.URL+"/auth" || got.RegistrationEndpoint != srv.URL+"/register" {
			t.Errorf("%s: got %+v", p, got)
		}
	}
}

func Test認可サーバーのメタデータをパスの無いissuerで見つける(t *testing.T) {
	for _, p := range []string{"/.well-known/oauth-authorization-server", "/.well-known/openid-configuration"} {
		srv := asServer(t, p, "", asDoc)
		if _, err := FindAuthServer(context.Background(), srv.Client(), srv.URL); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func Test認可サーバーがS256に対応しなければ断る(t *testing.T) {
	for _, doc := range []string{
		strings.Replace(asDoc, `"plain","S256"`, `"plain"`, 1),
		strings.Replace(asDoc, `,"code_challenge_methods_supported":["plain","S256"]`, ``, 1),
	} {
		srv := asServer(t, "/.well-known/oauth-authorization-server", "", doc)
		_, err := FindAuthServer(context.Background(), srv.Client(), srv.URL)
		if err == nil || !strings.Contains(err.Error(), "S256") {
			t.Errorf("err = %v, want S256", err)
		}
	}
}

func Test認可サーバーのメタデータのissuerがちがえば断る(t *testing.T) {
	srv := asServer(t, "/.well-known/oauth-authorization-server", "/other", asDoc)
	_, err := FindAuthServer(context.Background(), srv.Client(), srv.URL)
	if err == nil || !strings.Contains(err.Error(), "issuer") {
		t.Errorf("err = %v, want issuer", err)
	}
}

func Testこのマシンの外のhttpの宛先は読まない(t *testing.T) {
	_, err := FindResource(context.Background(), http.DefaultClient, "https://mcp.example.com/mcp", Challenge401{ResourceMetadata: "http://mcp.example.com/prm"})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "https") { // oauthex は「HTTPS」と書く
		t.Errorf("FindResource: err = %v, want https", err)
	}
	srv := asServer(t, "/.well-known/oauth-authorization-server", "", strings.Replace(asDoc, `"{URL}/token"`, `"http://as.example.com/token"`, 1))
	_, err = FindAuthServer(context.Background(), srv.Client(), srv.URL)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "https") { // oauthex は「HTTPS」と書く
		t.Errorf("FindAuthServer: err = %v, want https", err)
	}
}

func TestSafeURLはhttpsとこのマシンのhttpだけを通す(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://a.example.com/x": true, "http://127.0.0.1:8080/x": true, "http://localhost/x": true, "http://[::1]:1/x": true,
		"http://a.example.com/x": false, "ftp://127.0.0.1/x": false, "https:///x": false, "": false,
	} {
		if err := SafeURL(u); (err == nil) != ok {
			t.Errorf("SafeURL(%q) = %v, want ok=%v", u, err, ok)
		}
	}
}

func TestScopeは401のscopeを先に無ければscopesSupportedを使う(t *testing.T) {
	res := &oauthex.ProtectedResourceMetadata{ScopesSupported: []string{"rhcw:read", "offline_access"}}
	if got := PickScope(Challenge401{Scope: "a b"}, res); got != "a b" {
		t.Errorf("with challenge scope: %q", got)
	}
	if got := PickScope(Challenge401{}, res); got != "rhcw:read offline_access" {
		t.Errorf("without challenge scope: %q", got)
	}
	if got := PickScope(Challenge401{}, &oauthex.ProtectedResourceMetadata{}); got != "" {
		t.Errorf("none: %q", got)
	}
}

func TestProtectedResourceMetadataのresourceはMCPのURLとちょうど同じでなければ断る(t *testing.T) {
	// RFC 9728 3.3: resource は、メタデータを取りに行くのに使った resource の識別子と同じでなければならない
	// （W43 から。前は MCP の URL を含む上のパスも受けていた）
	for _, res := range []string{"{URL}", "{URL}/", "{URL}/mcp/"} {
		srv := serveJSON(t, map[string]string{
			"/.well-known/oauth-protected-resource/mcp": `{"resource":"` + res + `","authorization_servers":["{URL}/as"]}`,
		})
		if _, err := FindResource(context.Background(), srv.Client(), srv.URL+"/mcp", Challenge401{}); err == nil {
			t.Errorf("resource %s: accepted", res)
		}
	}
}
