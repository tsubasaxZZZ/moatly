package main

// テストリスト（中継を前と後ろに分け、unix ソケットでつなぐ）
//   [x] 前の中継は、TCP で受けた要求をソケットの先へ流し、応答を戻す（中身は見ない）
//   [x] 前の中継は、ソケットがまだ無ければ少し待ってからつなぐ（後ろが起動する途中の競争）
//   → 前の中継は、待ってもソケットにつなげなければ、受けた接続を閉じる（つなげないときの return と defer で最初から満たす。テストは書かない）
//   [x] 後ろの中継はソケットで待ち受ける。前に残ったソケットのファイルがあっても待ち受けられる
//   [x] 役割は LLM_ROLE で選ぶ。front は上流の設定を要らない。back は今の設定が要る。知らない値なら起動しない

import (
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// shortSocket は、テスト用のソケットのパス（unix ソケットのパスは短くないといけないので、一時のフォルダの直下）。
func shortSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "al")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "s")
}

// serveHTTPOn は、ソケット path で HTTP を待ち受ける偽物の後ろの中継。
func serveHTTPOn(t *testing.T, path string, h http.HandlerFunc) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
}

// startFront は、前の中継を 127.0.0.1 の空いたポートで動かし、その URL を返す。
func startFront(t *testing.T, sock string, wait time.Duration) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go Forward(l, sock, wait)
	return "http://" + l.Addr().String()
}

func get(t *testing.T, url string) (int, string, error) {
	t.Helper()
	c := http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), nil
}

func Test前の中継はTCPで受けた要求をソケットの先へ流し応答を戻す(t *testing.T) {
	sock := shortSocket(t)
	serveHTTPOn(t, sock, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "back saw "+r.Method+" "+r.URL.Path)
	})
	code, body, err := get(t, startFront(t, sock, time.Second)+"/api/version")
	if err != nil || code != 200 || body != "back saw GET /api/version" {
		t.Errorf("got %d %q %v", code, body, err)
	}
}

func Test前の中継はソケットがまだ無ければ少し待ってからつなぐ(t *testing.T) {
	sock := shortSocket(t)
	url := startFront(t, sock, 3*time.Second)
	go func() {
		time.Sleep(300 * time.Millisecond)
		serveHTTPOn(t, sock, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "late") })
	}()
	code, body, err := get(t, url+"/")
	if err != nil || code != 200 || body != "late" {
		t.Errorf("got %d %q %v", code, body, err)
	}
}

func Test後ろの中継は前に残ったソケットのファイルがあってもソケットで待ち受ける(t *testing.T) {
	sock := shortSocket(t)
	old, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	// 前の後ろの中継が消えたあとに残ったファイル（Go の Close は消すので、消さない設定にする）
	old.(*net.UnixListener).SetUnlinkOnClose(false)
	old.Close()

	l, err := ListenSocket(sock)
	if err != nil {
		t.Fatalf("ListenSocket = %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "back") })}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	code, body, err := get(t, startFront(t, sock, time.Second)+"/")
	if err != nil || code != 200 || body != "back" {
		t.Errorf("got %d %q %v", code, body, err)
	}
}
