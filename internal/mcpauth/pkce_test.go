package mcpauth

// テストリスト（W42: 外の MCP の OAuth）
//
// PKCE
// - [x] verifier は 43〜128 文字の unreserved な文字で、毎回ちがう
// - [x] challenge は verifier の SHA-256 の base64url（埋めなし）。RFC 7636 の例と同じ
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

import (
	"regexp"
	"testing"
)

func TestVerifierは43から128文字のunreservedな文字で毎回ちがう(t *testing.T) {
	a, b := NewVerifier(), NewVerifier()
	if !regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`).MatchString(a) {
		t.Fatalf("verifier %q is not 43-128 unreserved characters", a)
	}
	if a == b {
		t.Fatal("two verifiers are the same")
	}
}

func TestChallengeはRFC7636の例と同じ(t *testing.T) {
	got := Challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if want := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"; got != want {
		t.Fatalf("Challenge = %q, want %q", got, want)
	}
}
