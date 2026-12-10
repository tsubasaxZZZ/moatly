package doctor

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

func TestHTTPGet_状態コードと本文を返し大きな本文は切る(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte(strings.Repeat("x", maxBody+10)))
	}))
	defer srv.Close()
	status, body, err := HTTPGet(srv.URL+"/api/tags", launch.LLMTLS{})
	if err != nil || status != http.StatusTeapot || len(body) != maxBody {
		t.Errorf("HTTPGet = %d, %d bytes, %v", status, len(body), err)
	}
}

func TestHTTPGet_リダイレクトをたどらない(t *testing.T) {
	other := false
	dst := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { other = true }))
	defer dst.Close()
	srv := httptest.NewServer(http.RedirectHandler(dst.URL, http.StatusFound))
	defer srv.Close()
	status, _, err := HTTPGet(srv.URL, launch.LLMTLS{})
	if err != nil || status != http.StatusFound || other {
		t.Errorf("HTTPGet = %d, %v, 別の宛先に行った = %v", status, err, other)
	}
}

func TestHTTPGet_insecureなら自己署名のhttpsにも届きそうでなければ届かない(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	if status, body, err := HTTPGet(srv.URL, launch.LLMTLS{InsecureSkipVerify: true}); err != nil || status != http.StatusOK || string(body) != "ok" {
		t.Errorf("insecure: %d %q %v", status, body, err)
	}
	if _, _, err := HTTPGet(srv.URL, launch.LLMTLS{}); err == nil {
		t.Error("証明書を確かめるのに、自己署名の相手に届いた")
	}
}
