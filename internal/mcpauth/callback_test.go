package mcpauth

import (
	"context"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, u string) int {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func waitAsync(cb *Callback, ctx context.Context, state string) chan [2]any {
	ch := make(chan [2]any, 1)
	go func() {
		code, err := cb.Wait(ctx, state)
		ch <- [2]any{code, err}
	}()
	return ch
}

func Testコールバックは127001の一時のポートで受けcodeを返す(t *testing.T) {
	cb, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer cb.Close()
	if !regexp.MustCompile(`^http://127\.0\.0\.1:\d+/callback$`).MatchString(cb.RedirectURI()) {
		t.Fatalf("RedirectURI = %q", cb.RedirectURI())
	}
	done := waitAsync(cb, context.Background(), "st")
	if s := get(t, cb.RedirectURI()+"?code=the-code&state=st"); s != 200 {
		t.Errorf("status = %d", s)
	}
	r := <-done
	if r[0] != "the-code" || r[1] != nil {
		t.Errorf("Wait = %v", r)
	}
}

func Testコールバックはstateがちがえばcodeを使わず正しいものを待ち続ける(t *testing.T) {
	cb, _ := Listen(0)
	defer cb.Close()
	done := waitAsync(cb, context.Background(), "st")
	if s := get(t, cb.RedirectURI()+"?code=evil&state=other"); s != 400 {
		t.Errorf("wrong state: status = %d", s)
	}
	if s := get(t, cb.RedirectURI()+"?error=access_denied"); s != 400 {
		t.Errorf("no state: status = %d", s)
	}
	get(t, cb.RedirectURI()+"?code=good&state=st")
	if r := <-done; r[0] != "good" {
		t.Errorf("Wait = %v", r)
	}
}

func Testコールバックにerrorが返ればそれを伝える(t *testing.T) {
	cb, _ := Listen(0)
	defer cb.Close()
	done := waitAsync(cb, context.Background(), "st")
	get(t, cb.RedirectURI()+"?error=access_denied&error_description=user+said+no&state=st")
	r := <-done
	err, _ := r[1].(error)
	if err == nil || !strings.Contains(err.Error(), "access_denied") || !strings.Contains(err.Error(), "user said no") {
		t.Errorf("Wait = %v", r)
	}
}

func Testコールバックは時間切れで止まる(t *testing.T) {
	cb, _ := Listen(0)
	defer cb.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := cb.Wait(ctx, "st")
	if !errors.Is(err, ErrTimedOut) {
		t.Errorf("err = %v", err)
	}
}

func Testコールバックは前と同じポートを試し使えなければ別のポートで受ける(t *testing.T) {
	busy, _ := net.Listen("tcp", "127.0.0.1:0")
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	cb, err := Listen(port)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cb.RedirectURI(), ":"+strconv.Itoa(port)+"/") {
		t.Errorf("used the busy port: %s", cb.RedirectURI())
	}
	free := cb.Port()
	cb.Close()
	cb2, err := Listen(free)
	if err != nil {
		t.Fatal(err)
	}
	defer cb2.Close()
	if cb2.Port() != free {
		t.Errorf("Port = %d, want %d", cb2.Port(), free)
	}
}
