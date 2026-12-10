package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// relayNames は、後ろの中継（コンテナ）からホストを指す名前（Podman・Docker）。
var relayNames = []string{"host.containers.internal", "host.docker.internal"}

// tlsConfig は、自己署名の CA とサーバー証明書を起動のときに作り、CA の PEM を dir に書いて、https の設定を返す。
// 届いた名前（SNI）ごとに、別の CA が署名した証明書を出す:
//
//	localhost（と名前なし。ホストの moatly・moatly doctor から見た名前）   host-ca.pem の CA
//	relayNames（後ろの中継から見た名前）                                   relay-ca.pem の CA
//
// ca.pem は両方の CA を持つ（ふつうに使うときは、これを llm.ca_file に書く）。
// CA を分けるのは、「ホストの確かめは通るが、中継は断る」場面（host-ca.pem だけを信頼する）を結合テストで作るため。
func tlsConfig(dir string) (*tls.Config, error) {
	hostCA, hostCert, err := issue("echo-llm host CA", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")})
	if err != nil {
		return nil, err
	}
	relayCA, relayCert, err := issue("echo-llm relay CA", relayNames, nil)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	for name, data := range map[string][]byte{
		"host-ca.pem":  hostCA,
		"relay-ca.pem": relayCA,
		"ca.pem":       append(append([]byte{}, hostCA...), relayCA...),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return nil, err
		}
	}
	return &tls.Config{
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			for _, n := range relayNames {
				if hello.ServerName == n {
					return &relayCert, nil
				}
			}
			return &hostCert, nil
		},
	}, nil
}

// issue は、自己署名の CA（名前 cn）と、その CA が署名したサーバー証明書（names・ips 向け）を作る。CA は PEM で返す。
func issue(cn string, names []string, ips []net.IP) ([]byte, tls.Certificate, error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	now := time.Now()
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "echo-llm"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: names, IPAddresses: ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caTmpl, &key.PublicKey, caKey)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}),
		tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}
