// echo-llm は、結合テスト（tests/integration）で使う偽物の LLM（Ollama の形）。
// 受けた本文をそのまま返すので、中継が上流に何を送ったか（model の書き換えなど）を柵の中から確かめられる。
// 起動の前の確かめが通るよう、/api/version と /api/tags（モデル echo-model:1b）に答える。
// -auth-log を付けると、本文のある要求で受けた Authorization ヘッダーを 1 行ずつそのファイルに足す（中継がキーを付けたかを見る）。
//
// -tls <フォルダ> を付けると、自己署名の CA とサーバー証明書を起動のときに作り、https で待ち受ける。
// CA の PEM は、そのフォルダの ca.pem・host-ca.pem・relay-ca.pem に書く（tls.go）。
//
//	go build -o /tmp/echo-llm ./tests/echo-llm && /tmp/echo-llm -addr 127.0.0.1:11999
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:11999", "listen address")
	flag.StringVar(&authLog, "auth-log", "", "file to append the Authorization header of each POST to")
	tlsDir := flag.String("tls", "", "serve https with a certificate made at start, and write the CA certificates (PEM) into this folder")
	flag.Parse()
	if *tlsDir == "" {
		log.Fatal(http.ListenAndServe(*addr, http.HandlerFunc(serve)))
	}
	cfg, err := tlsConfig(*tlsDir)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: *addr, Handler: http.HandlerFunc(serve), TLSConfig: cfg}
	log.Fatal(srv.ListenAndServeTLS("", ""))
}

var authLog string

func serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/version":
		_, _ = io.WriteString(w, `{"version":"0.0.0-echo"}`)
	case r.Method == http.MethodGet && r.URL.Path == "/api/tags":
		_, _ = io.WriteString(w, `{"models":[{"name":"echo-model:1b"}]}`)
	case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"echo-model:1b","object":"model"}]}`)
	default:
		if authLog != "" {
			if f, err := os.OpenFile(authLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
				fmt.Fprintln(f, r.Header.Get("Authorization"))
				f.Close()
			}
		}
		_, _ = io.Copy(w, r.Body)
	}
}
