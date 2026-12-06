package main

import (
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"time"
)

// Forward は、前の中継。l で受けた接続を、ソケット sock の先（後ろの中継）へそのまま流す（中身は見ない）。
// 前の中継はキーも宛先も持たず、エージェントの内側のネットワークにだけいる。
func Forward(l net.Listener, sock string, wait time.Duration) error {
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go pipe(c, sock, wait)
	}
}

// pipe は、接続 c とソケットの先を、両方向とも書き終わるまでつなぐ。
func pipe(c net.Conn, sock string, wait time.Duration) {
	defer c.Close()
	s, err := dialSocket(sock, wait)
	if err != nil {
		return
	}
	defer s.Close()
	done := make(chan struct{})
	go func() {
		io.Copy(s, c)
		closeWrite(s)
		close(done)
	}()
	io.Copy(c, s)
	closeWrite(c)
	<-done
}

// closeWrite は、こちらからは書き終えたことを相手に伝える（読む向きは開けたまま）。
func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		cw.CloseWrite()
	}
}

// dialSocket は、ソケットにつなぐ。後ろの中継が起動する途中でまだ無ければ、wait のあいだ待ちながら試し直す。
func dialSocket(sock string, wait time.Duration) (net.Conn, error) {
	deadline := time.Now().Add(wait)
	for {
		s, err := net.Dial("unix", sock)
		if err == nil || time.Now().After(deadline) {
			return s, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// ListenSocket は、後ろの中継がソケット path で待ち受ける（TCP のポートはどこにも開けない）。
// 作り直す前の後ろの中継のソケットのファイルが残っていれば消す（ソケットでないものは消さない）。
func ListenSocket(path string) (net.Listener, error) {
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode().Type() != fs.ModeSocket {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	return net.Listen("unix", path)
}
