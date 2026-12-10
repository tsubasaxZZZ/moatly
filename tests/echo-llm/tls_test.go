package main

// テストリスト（echo-llm の -tls: 自己署名の CA とサーバー証明書を起動のときに作り、https で待ち受ける）
//   [x] localhost（ホストの moatly から見た名前）で届くと、host-ca.pem の CA が署名した証明書を出す。relay-ca.pem では確かめられない
//   [x] コンテナからホストを指す名前（後ろの中継から見た名前）で届くと、relay-ca.pem の CA が署名した証明書を出す。host-ca.pem では確かめられない
//   [x] ca.pem は両方の CA を持ち、どちらの名前でも確かめられる
//       （名前で CA を分けるのは、ホストの確かめは通り、中継だけが断る場面を結合テストで作るため）

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestTLS_名前ごとに別のCAの証明書を出しca_pemは両方を持つ(t *testing.T) {
	dir := t.TempDir()
	cfg, err := tlsConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) { _ = c.(*tls.Conn).Handshake(); c.Close() }(c)
		}
	}()
	pool := func(name string) *x509.CertPool {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		p := x509.NewCertPool()
		if !p.AppendCertsFromPEM(data) {
			t.Fatalf("%s に証明書が無い", name)
		}
		return p
	}
	for _, c := range []struct {
		server, ca string
		ok         bool
	}{
		{"localhost", "host-ca.pem", true},
		{"localhost", "relay-ca.pem", false},
		{"localhost", "ca.pem", true},
		{"host.containers.internal", "relay-ca.pem", true},
		{"host.containers.internal", "host-ca.pem", false},
		{"host.containers.internal", "ca.pem", true},
		{"host.docker.internal", "relay-ca.pem", true},
		{"host.docker.internal", "host-ca.pem", false},
	} {
		conn, err := tls.Dial("tcp", l.Addr().String(), &tls.Config{ServerName: c.server, RootCAs: pool(c.ca)})
		if err == nil {
			conn.Close()
		}
		if (err == nil) != c.ok {
			t.Errorf("%s を %s で確かめる: err = %v, want ok=%v", c.server, c.ca, err, c.ok)
		}
	}
}
