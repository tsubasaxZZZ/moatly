package mcpauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var t0 = time.Unix(1_000_000, 0).UTC()

func TestDueは期限の半分を過ぎるまでは偽で過ぎたら真(t *testing.T) {
	st := State{IssuedAt: t0, ExpiresAt: t0.Add(10 * time.Minute)}
	if st.Due(t0.Add(4*time.Minute + 59*time.Second)) {
		t.Error("due before half")
	}
	if !st.Due(t0.Add(5 * time.Minute)) {
		t.Error("not due at half")
	}
	if (State{IssuedAt: t0}).Due(t0.Add(1000 * time.Hour)) {
		t.Error("due without an expiry")
	}
}

// refreshServer は、呼ばれた回数を数え、毎回ちがうアクセストークンを返す偽のトークンの口。rotate なら新しいリフレッシュトークンも返す。
func refreshServer(t *testing.T, calls *atomic.Int32, rotate bool, status int) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		r.ParseForm()
		w.Header().Set("Content-Type", "application/json") // RFC 6749 5.1
		if status != 0 {
			w.WriteHeader(status)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		if r.PostForm.Get("refresh_token") != "rt-1" {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":"invalid_grant","error_description":"wrong refresh token"}`))
			return
		}
		ans := `{"access_token":"at-new-` + string(rune('0'+n)) + `","token_type":"Bearer","expires_in":600`
		if rotate {
			ans += `,"refresh_token":"rt-2"`
		}
		w.Write([]byte(ans + "}"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func savedStore(t *testing.T, tokenURL string) Store {
	s := testStore(t)
	if err := s.Save(State{URL: "https://m/mcp", Resource: "https://m/mcp", TokenEndpoint: tokenURL, Client: Client{ID: "cid"},
		RefreshToken: "rt-1", IssuedAt: t0, ExpiresAt: t0.Add(10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAccessToken("at-old"); err != nil {
		t.Fatal(err)
	}
	return s
}

func readFile(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRenewは期限の半分の前なら何もしない(t *testing.T) {
	var calls atomic.Int32
	srv := refreshServer(t, &calls, false, 0)
	s := savedStore(t, srv.URL)
	renewed, err := s.Renew(context.Background(), srv.Client(), t0.Add(time.Minute))
	if err != nil || renewed || calls.Load() != 0 {
		t.Errorf("renewed=%v err=%v calls=%d", renewed, err, calls.Load())
	}
}

func TestRenewは期限の半分を過ぎたら更新しアクセストークンと期限を書く(t *testing.T) {
	var calls atomic.Int32
	srv := refreshServer(t, &calls, false, 0)
	s := savedStore(t, srv.URL)
	now := t0.Add(6 * time.Minute)
	renewed, err := s.Renew(context.Background(), srv.Client(), now)
	if err != nil || !renewed {
		t.Fatalf("renewed=%v err=%v", renewed, err)
	}
	if got := readFile(t, s.TokenFile); got != "at-new-1\n" {
		t.Errorf("token file = %q", got)
	}
	st, _ := s.Load()
	if !st.IssuedAt.Equal(now) || !st.ExpiresAt.Equal(now.Add(600*time.Second)) || st.RefreshToken != "rt-1" {
		t.Errorf("state = %+v", st)
	}
}

func TestRenewはリフレッシュトークンが置き換わったら新しいものを保存する(t *testing.T) {
	var calls atomic.Int32
	srv := refreshServer(t, &calls, true, 0)
	s := savedStore(t, srv.URL)
	if _, err := s.Renew(context.Background(), srv.Client(), t0.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Load(); st.RefreshToken != "rt-2" {
		t.Errorf("refresh token = %q", st.RefreshToken)
	}
}

func TestRenewはいくつ同時に呼ばれてもロックの中で1つだけが更新する(t *testing.T) {
	var calls atomic.Int32
	// リフレッシュトークンが置き換わる（2 度目に古いものを使うと invalid_grant になる）
	srv := refreshServer(t, &calls, true, 0)
	s := savedStore(t, srv.URL)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Renew(context.Background(), srv.Client(), t0.Add(6*time.Minute))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("token endpoint called %d times", calls.Load())
	}
}

func TestRenewはリフレッシュトークンが断られたらサインインし直しを求める(t *testing.T) {
	var calls atomic.Int32
	srv := refreshServer(t, &calls, false, 400)
	s := savedStore(t, srv.URL)
	_, err := s.Renew(context.Background(), srv.Client(), t0.Add(6*time.Minute))
	if !errors.Is(err, ErrSignInAgain) {
		t.Errorf("err = %v", err)
	}
	if got := readFile(t, s.TokenFile); got != "at-old\n" {
		t.Errorf("token file changed: %q", got)
	}
}

func TestRenewはリフレッシュトークンが無ければサインインし直しを求める(t *testing.T) {
	s := testStore(t)
	s.Save(State{TokenEndpoint: "https://as/token", IssuedAt: t0, ExpiresAt: t0.Add(time.Minute)})
	_, err := s.Renew(context.Background(), http.DefaultClient, t0.Add(time.Hour))
	if !errors.Is(err, ErrSignInAgain) {
		t.Errorf("err = %v", err)
	}
}
