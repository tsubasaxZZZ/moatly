package mcpauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/oauth2"
)

// Exchange は、認可コード code を、PKCE の verifier・リダイレクトの URI・resource（RFC 8707）付きでトークンに換える。
func Exchange(ctx context.Context, c *http.Client, endpoint string, cl Client, code, verifier, redirectURI, resource string) (*oauth2.Token, error) {
	return checkToken(endpoint, func() (*oauth2.Token, error) {
		return oauthConfig("", endpoint, cl, redirectURI, "").Exchange(context.WithValue(ctx, oauth2.HTTPClient, c), code,
			oauth2.VerifierOption(verifier), oauth2.SetAuthURLParam("resource", resource))
	})
}

// Refresh は、リフレッシュトークンで新しいアクセストークンを得る（resource 付き）。
// 応答にリフレッシュトークンが無ければ、前のもの refreshToken を返す。
func Refresh(ctx context.Context, c *http.Client, endpoint string, cl Client, refreshToken, resource string) (*oauth2.Token, error) {
	return checkToken(endpoint, func() (*oauth2.Token, error) {
		// oauth2 の更新は resource を付けられないので、送る前にフォームに足す
		hc := *c
		hc.Transport = addResource{base: c.Transport, resource: resource}
		ctx := context.WithValue(ctx, oauth2.HTTPClient, &hc)
		return oauthConfig("", endpoint, cl, "", "").TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken}).Token()
	})
}

// addResource は、トークンの口へのフォームに resource（RFC 8707）を足す。
type addResource struct {
	base     http.RoundTripper
	resource string
}

func (a addResource) RoundTrip(req *http.Request) (*http.Response, error) {
	b, err := io.ReadAll(req.Body)
	req.Body.Close()
	if err != nil {
		return nil, err
	}
	form, err := url.ParseQuery(string(b))
	if err != nil {
		return nil, err
	}
	form.Set("resource", a.resource)
	body := form.Encode()
	req = req.Clone(req.Context())
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(body)), nil }
	req.Body, _ = req.GetBody()
	req.ContentLength = int64(len(body))
	base := a.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

// validToken は、中継が Bearer に付けられるトークンの文字（containers/llm の validKey と同じ）。
var validToken = regexp.MustCompile(`^[A-Za-z0-9._~+/=:-]+$`)

// checkToken は、endpoint が安全な宛先かを確かめてから get でトークンを得て、中継が使える Bearer のトークンかを確かめる。
// 認可サーバーが断れば OAuthError を返す。
func checkToken(endpoint string, get func() (*oauth2.Token, error)) (*oauth2.Token, error) {
	if err := SafeURL(endpoint); err != nil {
		return nil, err
	}
	tok, err := get()
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		return nil, newOAuthError(re)
	}
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(tok.TokenType, "bearer") {
		return nil, fmt.Errorf("the authorization server returned a %q token, not a Bearer token", tok.TokenType)
	}
	if !validToken.MatchString(tok.AccessToken) {
		return nil, errors.New("the authorization server returned an access token with characters moatly cannot send")
	}
	return tok, nil
}

// OAuthError は、認可サーバーが断ったこと（Code は error の値。invalid_grant など）。
type OAuthError struct {
	Status int
	Code   string
	msg    string
}

func (e *OAuthError) Error() string { return e.msg }

// newOAuthError は、トークンの口の断りを、HTTP の状態・error・error_description の形にしたもの。
func newOAuthError(re *oauth2.RetrieveError) *OAuthError {
	e := &OAuthError{Code: re.ErrorCode}
	if re.Response != nil {
		e.Status = re.Response.StatusCode
	}
	e.msg = fmt.Sprintf("HTTP %d", e.Status)
	if re.ErrorCode != "" {
		e.msg += ": " + re.ErrorCode
	}
	if re.ErrorDescription != "" {
		e.msg += " (" + re.ErrorDescription + ")"
	}
	return e
}

// oauthConfig は、認可サーバーの口とクライアント cl の oauth2.Config。
// 秘密の無いクライアントと client_secret_post は client_id をフォームに、ほかの秘密は基本認証で送る。
func oauthConfig(authURL, tokenURL string, cl Client, redirectURI, scope string) *oauth2.Config {
	style := oauth2.AuthStyleInParams
	if cl.Secret != "" && cl.AuthMethod != "client_secret_post" {
		style = oauth2.AuthStyleInHeader
	}
	c := &oauth2.Config{ClientID: cl.ID, ClientSecret: cl.Secret, RedirectURL: redirectURI,
		Endpoint: oauth2.Endpoint{AuthURL: authURL, TokenURL: tokenURL, AuthStyle: style}}
	if scope != "" {
		c.Scopes = []string{scope}
	}
	return c
}
