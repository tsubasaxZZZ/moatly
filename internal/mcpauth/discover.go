package mcpauth

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// Challenge401 は、401 の WWW-Authenticate（Bearer）から読み取ったもの。
type Challenge401 struct {
	ResourceMetadata string // Protected Resource Metadata の URL（RFC 9728）
	Scope            string
}

// ParseChallenge は、WWW-Authenticate の Bearer の resource_metadata と scope を読む（Bearer でなければ空）。
func ParseChallenge(header string) Challenge401 {
	cs, _ := oauthex.ParseWWWAuthenticate([]string{header})
	for _, c := range cs {
		if c.Scheme == "bearer" {
			return Challenge401{ResourceMetadata: c.Params["resource_metadata"], Scope: c.Params["scope"]}
		}
	}
	return Challenge401{}
}

// FindResource は、MCP の URL mcpURL の Protected Resource Metadata を読む（401 の ch に URL があればそれを使う。
// 無ければ well-known の、パスを挟んだもの→根の順）。メタデータの resource は、取りに行くのに使った resource の識別子
// （MCP の URL。根の well-known なら根）とちょうど同じでなければ断る（RFC 9728 3.3。照合は oauthex が行う）。
func FindResource(ctx context.Context, c *http.Client, mcpURL string, ch Challenge401) (*oauthex.ProtectedResourceMetadata, error) {
	u, err := url.Parse(mcpURL)
	if err != nil {
		return nil, err
	}
	type try struct{ url, resource string }
	tries := []try{{ch.ResourceMetadata, mcpURL}}
	if ch.ResourceMetadata == "" {
		root := u.Scheme + "://" + u.Host
		tries = []try{{root + "/.well-known/oauth-protected-resource", root}}
		if p := strings.TrimSuffix(u.EscapedPath(), "/"); p != "" {
			tries = append([]try{{root + "/.well-known/oauth-protected-resource" + p, mcpURL}}, tries...)
		}
	}
	var errs []error
	for _, t := range tries {
		r, err := oauthex.GetProtectedResourceMetadata(ctx, t.url, t.resource, discoveryClient(c))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if len(r.AuthorizationServers) == 0 {
			return nil, fmt.Errorf("the MCP server at %s names no authorization server", mcpURL)
		}
		return r, nil
	}
	return nil, fmt.Errorf("cannot read the MCP server's protected resource metadata: %w", errors.Join(errs...))
}

// FindAuthServer は、issuer の認可サーバーのメタデータを、MCP の仕様の順に探して読む。
// issuer が合わない・S256（PKCE）に対応しないものは断る。
func FindAuthServer(ctx context.Context, c *http.Client, issuer string) (*oauthex.AuthServerMeta, error) {
	u, err := url.Parse(issuer)
	if err != nil {
		return nil, err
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
	var as *oauthex.AuthServerMeta
	var errs []error
	for _, m := range urls {
		// 4xx なら nil, nil（次の URL へ）。issuer の照合と、口の URL の scheme の確かめは oauthex が行う
		if as, err = oauthex.GetAuthServerMeta(ctx, m, issuer, discoveryClient(c)); as != nil {
			break
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", m, err))
		}
	}
	if as == nil {
		if len(errs) == 0 {
			errs = append(errs, fmt.Errorf("none of %s was found", strings.Join(urls, ", ")))
		}
		return nil, fmt.Errorf("cannot read the authorization server's metadata: %w", errors.Join(errs...))
	}
	if !slices.Contains(as.CodeChallengeMethodsSupported, "S256") {
		return nil, fmt.Errorf("the authorization server %s does not support PKCE with S256; moatly does not sign in without it", issuer)
	}
	if as.AuthorizationEndpoint == "" || as.TokenEndpoint == "" {
		return nil, fmt.Errorf("the authorization server %s names no authorization or token endpoint", issuer)
	}
	for _, e := range []string{as.AuthorizationEndpoint, as.TokenEndpoint, as.RegistrationEndpoint} {
		if e == "" {
			continue
		}
		if err := SafeURL(e); err != nil {
			return nil, err
		}
	}
	return as, nil
}

// discoveryClient は、oauthex にメタデータを読ませる HTTP のクライアント。
// oauthex は、Transport の無いクライアントでは、このマシンの中のネットワーク（10.0.0.0/8 など）の宛先を断る。
// moatly は人が足した MCP のサーバー（社内のものもある）に問い合わせるので、ほかの宛先と同じく、
// https かこのマシンの http なら読む（SafeURL）。
func discoveryClient(c *http.Client) *http.Client {
	if c.Transport != nil {
		return c
	}
	d := *c
	d.Transport = http.DefaultTransport
	return &d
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
func PickScope(ch Challenge401, res *oauthex.ProtectedResourceMetadata) string {
	if ch.Scope != "" {
		return ch.Scope
	}
	return strings.Join(res.ScopesSupported, " ")
}
