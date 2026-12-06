package mcpauth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"
)

// ErrTimedOut は、ブラウザでのサインインを待つあいだに時間が切れたこと。
var ErrTimedOut = errors.New("timed out waiting for the sign-in in the browser")

// Callback は、認可サーバーからのリダイレクトを 127.0.0.1 で受ける一時のサーバー（RFC 8252 のループバック）。
type Callback struct {
	ln  net.Listener
	srv *http.Server
	got chan result
	// state は、Wait が待つ state（Wait の前に届いたものは捨てる）
	state chan string
}

type result struct {
	code string
	err  error
}

// Listen は、127.0.0.1 の port で受ける（0 か、使えなければ一時のポート）。前のサインインのポートを渡すと、
// 登録したクライアントのリダイレクトの URI をそのまま使える。
func Listen(port int) (*Callback, error) {
	var ln net.Listener
	var err error
	if port > 0 {
		ln, err = net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	}
	if ln == nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return nil, err
		}
	}
	cb := &Callback{ln: ln, got: make(chan result, 1), state: make(chan string, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", cb.handle)
	cb.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go cb.srv.Serve(ln)
	return cb, nil
}

// RedirectURI は、登録と認可の要求に書くリダイレクトの URI。
func (cb *Callback) RedirectURI() string {
	return "http://127.0.0.1:" + strconv.Itoa(cb.Port()) + "/callback"
}

// Port は、受けているポート。
func (cb *Callback) Port() int { return cb.ln.Addr().(*net.TCPAddr).Port }

// noState は、Wait の前（待っている state が無い）。
const noState = ""

func (cb *Callback) handle(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var want string
	select {
	case want = <-cb.state:
		cb.state <- want
	default:
	}
	// state が合わない要求は、ほかのページやプログラムからのものかもしれないので使わない（待ち続ける）
	if want == noState || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(want)) != 1 {
		http.Error(w, "moatly: this sign-in does not match (state); close this page and try again", http.StatusBadRequest)
		return
	}
	var res result
	switch {
	case q.Get("error") != "":
		msg := q.Get("error")
		if d := q.Get("error_description"); d != "" {
			msg += " (" + d + ")"
		}
		res.err = fmt.Errorf("the authorization server refused the sign-in: %s", msg)
		http.Error(w, "moatly: the sign-in failed: "+msg+". You can close this page.", http.StatusOK)
	case q.Get("code") == "":
		http.Error(w, "moatly: no authorization code", http.StatusBadRequest)
		return
	default:
		res.code = q.Get("code")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "moatly: signed in. You can close this page and go back to the terminal.")
	}
	select {
	case cb.got <- res:
	default: // 2 度目以降は使わない
	}
}

// Wait は、state の合うリダイレクトが届くまで待ち、code を返す（ctx が切れたら ErrTimedOut）。
func (cb *Callback) Wait(ctx context.Context, state string) (string, error) {
	cb.state <- state
	select {
	case r := <-cb.got:
		return r.code, r.err
	case <-ctx.Done():
		return "", ErrTimedOut
	}
}

// Close は、受けるのをやめる。
func (cb *Callback) Close() {
	cb.srv.Close()
	cb.ln.Close() // Serve が動き出す前に閉じても、ポートを放す
}
