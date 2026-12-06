package mcpauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// tokenServer は、受けたフォームを form に入れ、answer を返す偽のトークンの口。
func tokenServer(t *testing.T, form *url.Values, user *string, answer string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			http.Error(w, "bad", 400)
			return
		}
		r.ParseForm()
		*form = r.PostForm
		if u, _, ok := r.BasicAuth(); ok && user != nil {
			*user = u
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(answer, "400 ") {
			w.WriteHeader(400)
			answer = answer[4:]
		}
		w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestExchangeはcodeをverifierとリダイレクトのURIとresource付きで交換する(t *testing.T) {
	var form url.Values
	srv := tokenServer(t, &form, nil, `{"access_token":"at-1","token_type":"Bearer","expires_in":300,"refresh_token":"rt-1"}`)
	tok, err := Exchange(context.Background(), srv.Client(), srv.URL, Client{ID: "cid"}, "the-code", "the-verifier", "http://127.0.0.1:5/callback", "https://mcp.example.com/mcp")
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "at-1" || tok.RefreshToken != "rt-1" || tok.ExpiresIn != 300 {
		t.Errorf("token = %+v", tok)
	}
	want := url.Values{"grant_type": {"authorization_code"}, "code": {"the-code"}, "code_verifier": {"the-verifier"},
		"redirect_uri": {"http://127.0.0.1:5/callback"}, "client_id": {"cid"}, "resource": {"https://mcp.example.com/mcp"}}
	if form.Encode() != want.Encode() {
		t.Errorf("form = %v\nwant %v", form, want)
	}
}

func TestRefreshはリフレッシュトークンとresource付きで更新する(t *testing.T) {
	var form url.Values
	srv := tokenServer(t, &form, nil, `{"access_token":"at-2","token_type":"bearer","expires_in":60}`)
	tok, err := Refresh(context.Background(), srv.Client(), srv.URL, Client{ID: "cid"}, "rt-1", "https://mcp.example.com/mcp")
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "at-2" || tok.RefreshToken != "rt-1" { // 応答に無ければ前のもの
		t.Errorf("token = %+v", tok)
	}
	want := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"rt-1"}, "client_id": {"cid"}, "resource": {"https://mcp.example.com/mcp"}}
	if form.Encode() != want.Encode() {
		t.Errorf("form = %v", form)
	}
}

func Testトークンの口が断ればOAuthのエラーを返す(t *testing.T) {
	var form url.Values
	srv := tokenServer(t, &form, nil, `400 {"error":"invalid_grant","error_description":"expired"}`)
	_, err := Refresh(context.Background(), srv.Client(), srv.URL, Client{ID: "cid"}, "rt-1", "r")
	oe, ok := err.(*OAuthError)
	if !ok || oe.Code != "invalid_grant" {
		t.Errorf("err = %#v", err)
	}
}

func Testトークンの応答がBearerでないか使えない文字を含めば断る(t *testing.T) {
	for _, ans := range []string{
		`{"access_token":"at","token_type":"mac"}`,
		`{"access_token":"","token_type":"Bearer"}`,
		`{"access_token":"a b\n","token_type":"Bearer"}`,
	} {
		var form url.Values
		srv := tokenServer(t, &form, nil, ans)
		if _, err := Refresh(context.Background(), srv.Client(), srv.URL, Client{ID: "cid"}, "rt", "r"); err == nil {
			t.Errorf("%s: no error", ans)
		}
	}
}

func Testクライアントに秘密があれば基本認証で送る(t *testing.T) {
	var form url.Values
	var user string
	srv := tokenServer(t, &form, &user, `{"access_token":"at","token_type":"Bearer"}`)
	if _, err := Refresh(context.Background(), srv.Client(), srv.URL, Client{ID: "cid", Secret: "sec"}, "rt", "r"); err != nil {
		t.Fatal(err)
	}
	if user != "cid" || form.Has("client_secret") {
		t.Errorf("user = %q form = %v", user, form)
	}
	if _, err := Refresh(context.Background(), srv.Client(), srv.URL, Client{ID: "cid", Secret: "sec", AuthMethod: "client_secret_post"}, "rt", "r"); err != nil {
		t.Fatal(err)
	}
	if form.Get("client_secret") != "sec" {
		t.Errorf("form = %v", form)
	}
}
