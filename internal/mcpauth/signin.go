package mcpauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNoSignIn は、MCP のサーバーがサインインを求めない（401 を返さない）こと。
var ErrNoSignIn = errors.New("the MCP server does not ask for a sign-in")

// SignIn は、ブラウザでのサインイン（認可コード＋PKCE）。
type SignIn struct {
	HTTP        *http.Client
	OpenBrowser func(url string) error // ブラウザで開く（失敗しても URL は Out に出す）
	Out         io.Writer
	Now         func() time.Time
	Timeout     time.Duration // ブラウザでのサインインを待つ長さ
}

// Probe は、トークンを付けずに MCP の URL へ initialize を送り、サインインを求めるか（401）を確かめる。
// 求めれば、WWW-Authenticate から読んだものを返す。求めなければ ErrNoSignIn。
func Probe(ctx context.Context, c *http.Client, mcpURL string) (Challenge401, error) {
	if err := SafeURL(mcpURL); err != nil {
		return Challenge401{}, err
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"moatly","version":"0"}}}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, mcpURL, strings.NewReader(body))
	if err != nil {
		return Challenge401{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := c.Do(req)
	if err != nil {
		return Challenge401{}, err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		return Challenge401{}, ErrNoSignIn
	}
	return ParseChallenge(resp.Header.Get("WWW-Authenticate")), nil
}

// Run は、mcpURL のサーバーにブラウザでサインインし、リフレッシュトークンなどを s.Dir に、アクセストークンを s.TokenFile に保存する。
func (si SignIn) Run(ctx context.Context, mcpURL string, s Store) error {
	ch, err := Probe(ctx, si.HTTP, mcpURL)
	if err != nil {
		return err
	}
	res, err := FindResource(ctx, si.HTTP, mcpURL, ch)
	if err != nil {
		return err
	}
	as, err := FindAuthServer(ctx, si.HTTP, res.AuthorizationServers[0])
	if err != nil {
		return err
	}
	scope := PickScope(ch, res)
	prev, _ := s.Load()
	cb, err := Listen(portOf(prev.RedirectURI))
	if err != nil {
		return err
	}
	defer cb.Close()
	client, err := pickClient(ctx, si.HTTP, as, prev, cb.RedirectURI(), scope)
	if err != nil {
		return err
	}
	verifier, state := NewVerifier(), randomString(24)
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {client.ID},
		"redirect_uri":          {cb.RedirectURI()},
		"code_challenge":        {Challenge(verifier)},
		"code_challenge_method": {"S256"},
		"state":                 {state},
		"resource":              {res.Resource},
	}
	if scope != "" {
		q.Set("scope", scope)
	}
	authURL := as.AuthorizationEndpoint
	if strings.Contains(authURL, "?") {
		authURL += "&" + q.Encode()
	} else {
		authURL += "?" + q.Encode()
	}
	fmt.Fprintf(si.Out, "Sign in to %s in your browser. If it does not open, open this URL:\n\n  %s\n\nWaiting for the sign-in (up to %s)...\n", mcpURL, authURL, si.Timeout)
	if si.OpenBrowser != nil {
		_ = si.OpenBrowser(authURL) // 開けなくても、上の URL を人が開ける
	}
	wctx, cancel := context.WithTimeout(ctx, si.Timeout)
	defer cancel()
	code, err := cb.Wait(wctx, state)
	if err != nil {
		return err
	}
	tok, err := Exchange(ctx, si.HTTP, as.TokenEndpoint, client, code, verifier, cb.RedirectURI(), res.Resource)
	if err != nil {
		return fmt.Errorf("the authorization server did not give a token: %w", err)
	}
	st := State{URL: mcpURL, Resource: res.Resource, Issuer: as.Issuer, TokenEndpoint: as.TokenEndpoint, Client: client,
		RedirectURI: cb.RedirectURI(), Scope: scope}.withToken(tok, si.Now())
	unlock, err := s.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.Save(st); err != nil {
		return err
	}
	return s.WriteAccessToken(tok.AccessToken)
}

// portOf は、ループバックのリダイレクトの URI のポート（読めなければ 0）。
func portOf(redirectURI string) int {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return 0
	}
	p, _ := strconv.Atoi(u.Port())
	return p
}

// pickClient は、サインインに使うクライアントを決める（MCP の仕様の順）。
// 認可サーバーが Client ID Metadata Document に対応すれば、登録せずに ClientMetadataURL を client_id に使う。
// 対応しなければ Dynamic Client Registration。前に登録したクライアントは、同じ認可サーバーで、
// 同じリダイレクトの URI で受けられるときだけ使い回す。
func pickClient(ctx context.Context, c *http.Client, as AuthServer, prev State, redirectURI, scope string) (Client, error) {
	if as.ClientIDMetadataDocumentSupported {
		return Client{ID: ClientMetadataURL, Kind: ClientCIMD}, nil
	}
	if prev.Client.Kind != ClientCIMD && prev.Client.ID != "" && prev.Issuer == as.Issuer && prev.RedirectURI == redirectURI {
		return prev.Client, nil
	}
	return Register(ctx, c, as, redirectURI, scope)
}
