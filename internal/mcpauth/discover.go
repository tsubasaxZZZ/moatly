package mcpauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Challenge401 は、401 の WWW-Authenticate（Bearer）から読み取ったもの。
type Challenge401 struct {
	ResourceMetadata string // Protected Resource Metadata の URL（RFC 9728）
	Scope            string
}

// ParseChallenge は、WWW-Authenticate の Bearer の resource_metadata と scope を読む（Bearer でなければ空）。
func ParseChallenge(header string) Challenge401 {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(header), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return Challenge401{}
	}
	p := authParams(rest)
	return Challenge401{ResourceMetadata: p["resource_metadata"], Scope: p["scope"]}
}

// authParams は、key=value・key="quoted value" をカンマで並べたものを読む（名前は小文字にする）。
func authParams(s string) map[string]string {
	out := map[string]string{}
	for {
		s = strings.TrimLeft(s, " \t,")
		k, rest, ok := strings.Cut(s, "=")
		if !ok {
			return out
		}
		k = strings.ToLower(strings.TrimSpace(k))
		rest = strings.TrimLeft(rest, " \t")
		var v string
		if strings.HasPrefix(rest, `"`) {
			var b strings.Builder
			i := 1
			for ; i < len(rest) && rest[i] != '"'; i++ {
				if rest[i] == '\\' && i+1 < len(rest) {
					i++
				}
				b.WriteByte(rest[i])
			}
			v, s = b.String(), rest[min(i+1, len(rest)):]
		} else {
			v, s, _ = strings.Cut(rest, ",")
			v = strings.TrimSpace(v)
		}
		out[k] = v
	}
}

// Resource は、MCP のサーバーの Protected Resource Metadata（RFC 9728）。
type Resource struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
	ScopesSupported      []string `json:"scopes_supported"`
}

// FindResource は、MCP の URL mcpURL の Protected Resource Metadata を読む（401 の ch に URL があればそれを使う）。
func FindResource(ctx context.Context, c *http.Client, mcpURL string, ch Challenge401) (Resource, error) {
	urls := []string{ch.ResourceMetadata}
	if ch.ResourceMetadata == "" {
		u, err := url.Parse(mcpURL)
		if err != nil {
			return Resource{}, err
		}
		urls = wellKnown(u, "oauth-protected-resource")
	}
	var r Resource
	if err := firstJSON(ctx, c, urls, &r); err != nil {
		return Resource{}, fmt.Errorf("cannot read the MCP server's protected resource metadata: %w", err)
	}
	if !covers(r.Resource, mcpURL) {
		return Resource{}, fmt.Errorf("the MCP server's protected resource metadata names %q, which does not match %s", r.Resource, mcpURL)
	}
	if len(r.AuthorizationServers) == 0 {
		return Resource{}, fmt.Errorf("the MCP server at %s names no authorization server", mcpURL)
	}
	return r, nil
}

// covers は、resource（PRM の resource）が MCP の URL mcpURL を指すか（同じ scheme・host で、パスが同じかその上）。
func covers(resource, mcpURL string) bool {
	r, err1 := url.Parse(resource)
	m, err2 := url.Parse(mcpURL)
	if err1 != nil || err2 != nil || r.Scheme != m.Scheme || !strings.EqualFold(r.Host, m.Host) || r.RawQuery != "" || r.Fragment != "" {
		return false
	}
	rp, mp := strings.TrimSuffix(r.Path, "/"), strings.TrimSuffix(m.Path, "/")
	return rp == mp || strings.HasPrefix(mp, rp+"/")
}

// wellKnown は、u の well-known の URL（パスがあれば、パスを挟んだもの→根の順）。
func wellKnown(u *url.URL, suffix string) []string {
	root := u.Scheme + "://" + u.Host + "/.well-known/" + suffix
	if p := strings.TrimSuffix(u.EscapedPath(), "/"); p != "" {
		return []string{root + p, root}
	}
	return []string{root}
}

// firstJSON は、urls を順に読み、最初に読めたものを v にする（404 などなら次へ）。
func firstJSON(ctx context.Context, c *http.Client, urls []string, v any) error {
	var errs []error
	for _, u := range urls {
		err := getJSON(ctx, c, u, v)
		if err == nil {
			return nil
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// maxDoc は、読むメタデータ・応答の大きさの上限。
const maxDoc = 1 << 20

// getJSON は、u を GET して JSON を v に読む（200 でなければエラー）。
func getJSON(ctx context.Context, c *http.Client, u string, v any) error {
	if err := SafeURL(u); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &httpError{URL: u, Status: resp.StatusCode}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxDoc)).Decode(v); err != nil {
		return fmt.Errorf("%s: not valid JSON: %w", u, err)
	}
	return nil
}

// httpError は、メタデータなどの GET が 200 でなかったこと。
type httpError struct {
	URL    string
	Status int
}

func (e *httpError) Error() string { return fmt.Sprintf("%s: HTTP %d", e.URL, e.Status) }

// AuthServer は、認可サーバーのメタデータ（RFC 8414・OpenID Connect Discovery）の使うところ。
type AuthServer struct {
	Issuer                        string   `json:"issuer"`
	AuthorizationEndpoint         string   `json:"authorization_endpoint"`
	TokenEndpoint                 string   `json:"token_endpoint"`
	RegistrationEndpoint          string   `json:"registration_endpoint"`
	CodeChallengeMethodsSupported []string `json:"code_challenge_methods_supported"`
	// ClientIDMetadataDocumentSupported は、Client ID Metadata Document（URL の client_id）を受けるか
	ClientIDMetadataDocumentSupported bool `json:"client_id_metadata_document_supported"`
}

// FindAuthServer は、issuer の認可サーバーのメタデータを、MCP の仕様の順に探して読む。
// issuer が合わない・S256（PKCE）に対応しないものは断る。
func FindAuthServer(ctx context.Context, c *http.Client, issuer string) (AuthServer, error) {
	u, err := url.Parse(issuer)
	if err != nil {
		return AuthServer{}, err
	}
	root := u.Scheme + "://" + u.Host
	p := strings.TrimSuffix(u.EscapedPath(), "/")
	urls := []string{root + "/.well-known/oauth-authorization-server", root + "/.well-known/openid-configuration"}
	if p != "" {
		urls = []string{
			root + "/.well-known/oauth-authorization-server" + p,
			root + "/.well-known/openid-configuration" + p,
			root + p + "/.well-known/openid-configuration",
		}
	}
	var as AuthServer
	if err := firstJSON(ctx, c, urls, &as); err != nil {
		return AuthServer{}, fmt.Errorf("cannot read the authorization server's metadata: %w", err)
	}
	if strings.TrimSuffix(as.Issuer, "/") != strings.TrimSuffix(issuer, "/") {
		return AuthServer{}, fmt.Errorf("the authorization server's metadata names the issuer %q, not %q", as.Issuer, issuer)
	}
	if !slices.Contains(as.CodeChallengeMethodsSupported, "S256") {
		return AuthServer{}, fmt.Errorf("the authorization server %s does not support PKCE with S256; moatly does not sign in without it", issuer)
	}
	if as.AuthorizationEndpoint == "" || as.TokenEndpoint == "" {
		return AuthServer{}, fmt.Errorf("the authorization server %s names no authorization or token endpoint", issuer)
	}
	for _, e := range []string{as.AuthorizationEndpoint, as.TokenEndpoint, as.RegistrationEndpoint} {
		if e == "" {
			continue
		}
		if err := SafeURL(e); err != nil {
			return AuthServer{}, err
		}
	}
	return as, nil
}

// SafeURL は、サインインで使う宛先 u が https か、このマシン（loopback）の http かを確かめる。
// トークンや認可コードが、このマシンの外へ暗号化されずに流れないように。
func SafeURL(u string) error {
	p, err := url.Parse(u)
	if err != nil {
		return err
	}
	if p.Host == "" {
		return fmt.Errorf("%q is not an absolute URL", u)
	}
	switch {
	case p.Scheme == "https":
		return nil
	case p.Scheme == "http" && isLoopback(p.Hostname()):
		return nil
	}
	return fmt.Errorf("%s must use https (http is allowed only on this machine)", u)
}

// isLoopback は、host がこのマシンを指すか（localhost・127.0.0.0/8・::1）。
func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// PickScope は、求める scope（MCP の仕様の順: 401 の scope、無ければ PRM の scopes_supported を全部。どちらも無ければ空）。
func PickScope(ch Challenge401, res Resource) string {
	if ch.Scope != "" {
		return ch.Scope
	}
	return strings.Join(res.ScopesSupported, " ")
}
