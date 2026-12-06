package mcpauth

// テストリスト（W42: 外の MCP の OAuth）
//
// PKCE（W43 から golang.org/x/oauth2 の GenerateVerifier・S256ChallengeOption が受け持つ。テストは signin と偽の認可サーバーで）
// 発見
// - [x] WWW-Authenticate の Bearer から resource_metadata と scope を取り出す
// - [x] resource_metadata が無ければ、well-known（パスを挟む→根）の順に Protected Resource Metadata を探す
// - [x] Protected Resource Metadata の resource が MCP の URL と合わなければ断る
// - [x] AS のメタデータを、パスの有無に応じた順（oauth-authorization-server→openid-configuration）で探す
// - [x] AS のメタデータに S256 が無ければ断る（PKCE が使えない）
// - [x] このマシンの外の http（https でない）の宛先は断る
// - [x] scope は WWW-Authenticate の scope、無ければ PRM の scopes_supported
// 登録
// - [x] registration_endpoint に redirect_uri・public client（none）で登録し、client_id を受け取る
// - [x] registration_endpoint が無ければ断る（CIMD は今は使わない）
// コールバック
// - [x] 127.0.0.1 の一時のポートで受け、code を返す
// - [x] state がちがえば断る（code を使わない）
// - [x] error が返れば、その error を伝える
// - [x] 時間切れで止まる
// - [x] 前と同じポートを試し、使えなければ別のポート
// トークン
// - [x] code を、code_verifier・redirect_uri・resource 付きで交換する
// - [x] リフレッシュに resource を付ける
// - [x] リフレッシュトークンが置き換わったら新しいものを保存する（返らなければ前のものを残す）
// 保存
// - [x] 状態（リフレッシュトークンなど）は <data>/mcp-oauth/<hash>/ に 0600（フォルダ 0700）
// - [x] アクセストークンは <data>/mcp/<hash>/token に、その場で書き直す（0600）
// - [x] フォルダやファイルがシンボリックリンクなら書かない
// 更新
// - [x] 期限の半分を過ぎるまでは更新しない、過ぎたら更新する
// - [x] 更新はファイルのロックの中で、状態を読み直してから（ほかの moatly が更新済みなら何もしない）
// - [x] 更新に失敗したら moatly mcp login <名前> を案内する
// - [x] 期限の表示（mcp list・doctor）

// W43: 自作の部品を MCP Go SDK（oauthex）と golang.org/x/oauth2 に替える（振る舞いは変えない）
// - [x] PKCE と認可の URL を oauth2 で作っても、サインインは同じ要求を送る
// - [x] code の交換・更新を oauth2 で行っても、同じフォーム（resource 付き）を送り、断りは OAuthError で返す
// - [x] 更新の応答にリフレッシュトークンが無ければ、前のものを返す（oauth2 の振る舞い。保存の結果は前と同じ）
// - [x] DCR を oauthex.RegisterClient で行っても、同じメタデータで登録し、断られたら CIMD の案内を出す
// - [x] 認可サーバーのメタデータを oauthex.GetAuthServerMeta で読んでも、同じ順に探し、issuer・S256・https を確かめる
// - [x] Protected Resource Metadata を oauthex で読み、resource は MCP の URL（根の well-known なら根）とちょうど同じものだけを受ける（RFC 9728 3.3）
// - [x] WWW-Authenticate を oauthex.ParseWWWAuthenticate で読んでも、Bearer の resource_metadata と scope を取り出す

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
