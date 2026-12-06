package doctor

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPGet_状態コードと本文を返し大きな本文は切る(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte(strings.Repeat("x", maxBody+10)))
	}))
	defer srv.Close()
	status, body, err := HTTPGet(srv.URL + "/api/tags")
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
	status, _, err := HTTPGet(srv.URL)
	if err != nil || status != http.StatusFound || other {
		t.Errorf("HTTPGet = %d, %v, 別の宛先に行った = %v", status, err, other)
	}
}
