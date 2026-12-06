package mcpauth

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func newSignIn(opened *string, out *bytes.Buffer) SignIn {
	return SignIn{HTTP: http.DefaultClient, OpenBrowser: browser(opened), Out: out, Now: func() time.Time { return t0 }, Timeout: 5 * time.Second}
}

func Testサインインは発見と登録とPKCEとresourceを通してトークンを保存する(t *testing.T) {
	f := newFakeAS(t)
	s := testStore(t)
	var opened string
	var out bytes.Buffer
	if err := newSignIn(&opened, &out).Run(context.Background(), f.URL()+"/mcp", s); err != nil {
		t.Fatal(err)
	}
	a := f.authorize
	if a.Get("response_type") != "code" || a.Get("client_id") != "cid-1" || a.Get("code_challenge_method") != "S256" ||
		a.Get("resource") != f.URL()+"/mcp" || a.Get("scope") != "tools:read offline_access" || a.Get("state") == "" {
		t.Errorf("authorize request = %v", a)
	}
	if f.token.Get("resource") != f.URL()+"/mcp" || f.token.Get("redirect_uri") != a.Get("redirect_uri") {
		t.Errorf("token request = %v", f.token)
	}
	if got := readFile(t, s.TokenFile); got != "at-1\n" {
		t.Errorf("token file = %q", got)
	}
	st, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if st.RefreshToken != "rt-1" || st.Client.ID != "cid-1" || st.Issuer != f.URL()+"/as" || st.TokenEndpoint != f.URL()+"/as/token" ||
		st.Resource != f.URL()+"/mcp" || !st.ExpiresAt.Equal(t0.Add(600*time.Second)) || st.RedirectURI != a.Get("redirect_uri") {
		t.Errorf("state = %+v", st)
	}
	if !hasAll(out.String(), opened) {
		t.Errorf("the sign-in URL was not shown: %q", out.String())
	}
}

func Testサインインを求めないサーバーにはサインインしない(t *testing.T) {
	f := newFakeAS(t)
	f.noAuth = true
	var opened string
	var out bytes.Buffer
	err := newSignIn(&opened, &out).Run(context.Background(), f.URL()+"/mcp", testStore(t))
	if !errors.Is(err, ErrNoSignIn) || opened != "" {
		t.Errorf("err = %v opened = %q", err, opened)
	}
}

func Test二度目のサインインは同じポートで受けて登録したクライアントを使い回す(t *testing.T) {
	f := newFakeAS(t)
	s := testStore(t)
	var opened string
	var out bytes.Buffer
	for range 2 {
		if err := newSignIn(&opened, &out).Run(context.Background(), f.URL()+"/mcp", s); err != nil {
			t.Fatal(err)
		}
	}
	if f.registered != 1 {
		t.Errorf("registered %d times", f.registered)
	}
}

func Test401にresourceMetadataが無くてもwellKnownからサインインできる(t *testing.T) {
	f := newFakeAS(t)
	f.header = "Bearer"
	var opened string
	var out bytes.Buffer
	if err := newSignIn(&opened, &out).Run(context.Background(), f.URL()+"/mcp", testStore(t)); err != nil {
		t.Fatal(err)
	}
	if f.authorize.Has("scope") {
		t.Errorf("asked for a scope nobody named: %v", f.authorize)
	}
}

func Testサインインが断られたら理由を伝えトークンを書かない(t *testing.T) {
	f := newFakeAS(t)
	f.deny = true
	s := testStore(t)
	var opened string
	var out bytes.Buffer
	err := newSignIn(&opened, &out).Run(context.Background(), f.URL()+"/mcp", s)
	if err == nil || !hasAll(err.Error(), "access_denied") {
		t.Errorf("err = %v", err)
	}
	if _, err := s.Load(); err == nil {
		t.Error("state was saved")
	}
}

func Test認可サーバーがCIMDに対応すれば登録せず文書のURLをclientIDに使う(t *testing.T) {
	f := newFakeAS(t)
	f.cimd = true
	s := testStore(t)
	var opened string
	var out bytes.Buffer
	if err := newSignIn(&opened, &out).Run(context.Background(), f.URL()+"/mcp", s); err != nil {
		t.Fatal(err)
	}
	if f.registered != 0 {
		t.Errorf("registered %d times", f.registered)
	}
	if f.authorize.Get("client_id") != ClientMetadataURL || f.token.Get("client_id") != ClientMetadataURL {
		t.Errorf("authorize client_id = %q, token client_id = %q", f.authorize.Get("client_id"), f.token.Get("client_id"))
	}
	st, _ := s.Load()
	if st.Client != (Client{ID: ClientMetadataURL, Kind: ClientCIMD}) {
		t.Errorf("client = %+v", st.Client)
	}
}

func Test認可サーバーがCIMDに対応しなければDCRで登録しその種類を残す(t *testing.T) {
	f := newFakeAS(t)
	s := testStore(t)
	var opened string
	var out bytes.Buffer
	if err := newSignIn(&opened, &out).Run(context.Background(), f.URL()+"/mcp", s); err != nil {
		t.Fatal(err)
	}
	st, _ := s.Load()
	if f.registered != 1 || st.Client.ID != "cid-1" || st.Client.Kind != ClientDCR {
		t.Errorf("registered %d, client = %+v", f.registered, st.Client)
	}
}

func Test前にDCRで登録していても認可サーバーがCIMDに対応すればCIMDに替える(t *testing.T) {
	f := newFakeAS(t)
	s := testStore(t)
	var opened string
	var out bytes.Buffer
	if err := newSignIn(&opened, &out).Run(context.Background(), f.URL()+"/mcp", s); err != nil {
		t.Fatal(err)
	}
	f.cimd = true
	if err := newSignIn(&opened, &out).Run(context.Background(), f.URL()+"/mcp", s); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Load(); st.Client.ID != ClientMetadataURL {
		t.Errorf("client = %+v", st.Client)
	}
}

func TestDCRで断られたらCIMDでmoatlyのドメインを許してもらう案内を出す(t *testing.T) {
	f := newFakeAS(t)
	f.regStatus = 403
	var opened string
	var out bytes.Buffer
	err := newSignIn(&opened, &out).Run(context.Background(), f.URL()+"/mcp", testStore(t))
	if err == nil || !hasAll(err.Error(), "403", "Client ID Metadata Documents", "tsubasaxzzz.github.io") {
		t.Errorf("err = %v", err)
	}
}
