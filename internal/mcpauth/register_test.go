package mcpauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

func TestRegisterはリダイレクトのURIと公開のクライアントで登録しclientIDを受け取る(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/register" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "bad", 400)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"client_id":"cid-1","token_endpoint_auth_method":"none"}`))
	}))
	defer srv.Close()
	c, err := Register(context.Background(), srv.Client(), &oauthex.AuthServerMeta{RegistrationEndpoint: srv.URL + "/register"}, "http://127.0.0.1:5555/callback", "a b")
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != "cid-1" || c.Secret != "" {
		t.Errorf("client = %+v", c)
	}
	if got["client_name"] != "moatly" || got["token_endpoint_auth_method"] != "none" || got["scope"] != "a b" {
		t.Errorf("request = %v", got)
	}
	ru, _ := got["redirect_uris"].([]any)
	gt, _ := got["grant_types"].([]any)
	if len(ru) != 1 || ru[0] != "http://127.0.0.1:5555/callback" || !slices.Contains(gt, any("authorization_code")) || !slices.Contains(gt, any("refresh_token")) {
		t.Errorf("request = %v", got)
	}
}

func TestRegisterは登録の口が無ければ断る(t *testing.T) {
	_, err := Register(context.Background(), http.DefaultClient, &oauthex.AuthServerMeta{Issuer: "https://as.example.com"}, "http://127.0.0.1:5555/callback", "")
	if err == nil || !strings.Contains(err.Error(), "registration") {
		t.Errorf("err = %v", err)
	}
}

func TestRegisterは登録が断られたらその理由を伝える(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"error":"invalid_redirect_uri","error_description":"no loopback"}`))
	}))
	defer srv.Close()
	_, err := Register(context.Background(), srv.Client(), &oauthex.AuthServerMeta{RegistrationEndpoint: srv.URL}, "http://127.0.0.1:5555/callback", "")
	if err == nil || !strings.Contains(err.Error(), "invalid_redirect_uri") || !strings.Contains(err.Error(), "no loopback") {
		t.Errorf("err = %v", err)
	}
}
