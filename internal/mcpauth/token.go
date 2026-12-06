package mcpauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Token は、トークンの口の応答。
type Token struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
}

// Exchange は、認可コード code を、PKCE の verifier・リダイレクトの URI・resource（RFC 8707）付きでトークンに換える。
func Exchange(ctx context.Context, c *http.Client, endpoint string, cl Client, code, verifier, redirectURI, resource string) (Token, error) {
	return postToken(ctx, c, endpoint, cl, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {verifier},
		"redirect_uri":  {redirectURI},
		"resource":      {resource},
	})
}

// Refresh は、リフレッシュトークンで新しいアクセストークンを得る（resource 付き）。
// 応答の RefreshToken が空なら、前のリフレッシュトークンをそのまま使う。
func Refresh(ctx context.Context, c *http.Client, endpoint string, cl Client, refreshToken, resource string) (Token, error) {
	return postToken(ctx, c, endpoint, cl, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"resource":      {resource},
	})
}

// validToken は、中継が Bearer に付けられるトークンの文字（containers/llm の validKey と同じ）。
var validToken = regexp.MustCompile(`^[A-Za-z0-9._~+/=:-]+$`)

func postToken(ctx context.Context, c *http.Client, endpoint string, cl Client, form url.Values) (Token, error) {
	if err := SafeURL(endpoint); err != nil {
		return Token{}, err
	}
	if cl.Secret == "" || cl.AuthMethod == "client_secret_post" {
		form.Set("client_id", cl.ID)
	}
	if cl.Secret != "" && cl.AuthMethod == "client_secret_post" {
		form.Set("client_secret", cl.Secret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if cl.Secret != "" && cl.AuthMethod != "client_secret_post" {
		// client_secret_basic（RFC 6749 2.3.1: 名前と秘密は form の形で符号化してから）
		req.SetBasicAuth(url.QueryEscape(cl.ID), url.QueryEscape(cl.Secret))
	}
	var tok Token
	if err := doJSON(c, req, &tok); err != nil {
		return Token{}, err
	}
	if !strings.EqualFold(tok.TokenType, "bearer") {
		return Token{}, fmt.Errorf("the authorization server returned a %q token, not a Bearer token", tok.TokenType)
	}
	if !validToken.MatchString(tok.AccessToken) {
		return Token{}, errors.New("the authorization server returned an empty access token or one with characters moatly cannot send")
	}
	return tok, nil
}
