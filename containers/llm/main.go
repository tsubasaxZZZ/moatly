package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// KeyFile は、API キーの場所（後ろの中継だけ）。moatly はキーのフォルダを /run/secrets/llm に読み取り専用でマウントする
// （internal/launch の KeyDirTarget）。フォルダごとなので、キーを置き直しても次の要求から新しいキーを読む。
const KeyFile = "/run/secrets/llm/key"

// SocketFile は、前と後ろの中継をつなぐソケット。moatly は、このフォルダに上流ごとの名前付きボリュームをマウントする
// （後ろは書き込み可、前は読み取り専用。internal/launch の relaySocketDir と同じ場所）。
const SocketFile = "/run/moatly-llm/llm.sock"

// socketWait は、前の中継が、後ろの中継のソケットができるのを待つ長さ（起動する途中の競争のため）。
const socketWait = 10 * time.Second

// configFromEnv は、moatly が渡す環境変数から設定を作る。
//
//	LLM_MODE         ollama | openai（ollama なら Ollama 独自の API も通す）
//	LLM_UPSTREAM     宛先の scheme://host:port
//	LLM_HOST_HEADER  宛先に送る Host ヘッダー
//	LLM_PREFIX       OpenAI 互換の API のパス（例 /v1。空でもよい）
//	LLM_MODEL        上流に送る model（エージェントが何を送っても、これに書き換える）
//	LLM_INSECURE_SKIP_VERIFY  1 なら https の上流の証明書を確かめない（無いか空か 0 なら確かめる。ほかの値なら起動しない）
//	LLM_CA_FILE      https の上流の証明書を確かめるのに、イメージの CA の一覧に加えて使う CA の PEM のファイル（無いか空なら足さない。
//	                 moatly は CA のフォルダを /run/moatly-ca に読み取り専用でマウントする。LLM_INSECURE_SKIP_VERIFY=1 とは一緒に渡せない）
func configFromEnv(lookup func(string) (string, bool)) (Config, error) {
	cfg := Config{KeyFile: KeyFile}
	for _, f := range []struct {
		name  string
		to    *string
		empty bool
	}{
		{"LLM_MODE", &cfg.Mode, false},
		{"LLM_UPSTREAM", &cfg.Upstream, false},
		{"LLM_HOST_HEADER", &cfg.HostHeader, false},
		{"LLM_PREFIX", &cfg.Prefix, true},
		{"LLM_MODEL", &cfg.Model, false},
	} {
		v, ok := lookup(f.name)
		if !ok || (v == "" && !f.empty) {
			return Config{}, fmt.Errorf("%s is not set", f.name)
		}
		*f.to = v
	}
	if cfg.Mode != "ollama" && cfg.Mode != "openai" {
		return Config{}, fmt.Errorf("LLM_MODE must be ollama or openai, not %q", cfg.Mode)
	}
	switch v, _ := lookup("LLM_INSECURE_SKIP_VERIFY"); v {
	case "", "0":
	case "1":
		cfg.InsecureSkipVerify = true
	default:
		return Config{}, fmt.Errorf("LLM_INSECURE_SKIP_VERIFY must be 1 or 0, not %q", v)
	}
	cfg.CAFile, _ = lookup("LLM_CA_FILE")
	if cfg.CAFile != "" && cfg.InsecureSkipVerify {
		return Config{}, fmt.Errorf("LLM_CA_FILE and LLM_INSECURE_SKIP_VERIFY=1 cannot be set together")
	}
	return cfg, nil
}

// serviceConfigFromEnv は、MCP と OpenTelemetry の後ろの中継（LLM_ROLE=service）の設定を環境変数から作る。
// 渡すのは種類と宛先だけ。何を通すか・鍵の付け方は、種類ごとの規則（service.go の policies）で決まる。
//
//	SVC_KIND         種類（policies にあるもの: mcp | otel）
//	SVC_NAME         moatly の設定での名前（mcp だけ。401 のときの案内に使う）
//	SVC_UPSTREAM     宛先の scheme://host:port
//	SVC_HOST_HEADER  宛先に送る Host ヘッダー
//	SVC_PATH         設定の URL のパス（mcp は通すパス、otel は基点のパスで空でもよい）
func serviceConfigFromEnv(lookup func(string) (string, bool)) (ServiceConfig, error) {
	kind, _ := lookup("SVC_KIND")
	p, ok := policies[kind]
	if !ok {
		return ServiceConfig{}, fmt.Errorf("SVC_KIND must be mcp or otel, not %q", kind)
	}
	cfg := ServiceConfig{Kind: kind, SecretFile: p.secretFile}
	for _, f := range []struct {
		name  string
		to    *string
		empty bool
		need  bool
	}{
		{"SVC_NAME", &cfg.Name, false, p.named},
		{"SVC_UPSTREAM", &cfg.Upstream, false, true},
		{"SVC_HOST_HEADER", &cfg.HostHeader, false, true},
		{"SVC_PATH", &cfg.Path, true, true},
	} {
		if !f.need {
			continue
		}
		v, ok := lookup(f.name)
		if !ok || (v == "" && !f.empty) {
			return ServiceConfig{}, fmt.Errorf("%s is not set", f.name)
		}
		*f.to = v
	}
	return cfg, nil
}

func main() {
	r, err := roleFromEnv(os.LookupEnv)
	if err != nil {
		log.Fatalf("moatly-llm: %v", err)
	}
	if r.front {
		l, err := net.Listen("tcp", ":11434")
		if err != nil {
			log.Fatalf("moatly-llm: %v", err)
		}
		log.Printf("moatly-llm: forwarding :11434 to %s", SocketFile)
		log.Fatal(Forward(l, SocketFile, socketWait))
	}
	var h http.Handler
	if r.svc != nil {
		h = NewServiceHandler(*r.svc)
	} else if h, err = NewHandler(r.cfg); err != nil {
		log.Fatalf("moatly-llm: %v", err)
	}
	l, err := ListenSocket(SocketFile)
	if err != nil {
		log.Fatalf("moatly-llm: %v", err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 30 * time.Second}
	if r.svc != nil {
		to := strings.TrimSpace(policies[r.svc.Kind].what + " " + r.svc.Name)
		log.Printf("moatly-llm: relaying %s to the %s (%s%s)", SocketFile, to, r.svc.Upstream, r.svc.Path)
	} else {
		log.Printf("moatly-llm: relaying %s to %s (%s, model %s)", SocketFile, r.cfg.Upstream, r.cfg.Mode, r.cfg.Model)
		if r.cfg.InsecureSkipVerify {
			log.Printf("moatly-llm: WARNING: not verifying the TLS certificate of %s (llm.insecure_skip_verify)", r.cfg.Upstream)
		}
		if r.cfg.CAFile != "" {
			log.Printf("moatly-llm: also trusting the CA certificates in %s (llm.ca_file)", r.cfg.CAFile)
		}
	}
	log.Fatal(srv.Serve(l))
}

// role は、この中継の役割と、後ろの中継の設定。
//
//	LLM_ROLE=front  前の中継。エージェントの内側のネットワークで :11434 を受け、ソケットへ流すだけ（キー・宛先を持たない）
//	LLM_ROLE=back   後ろの中継。ソケットだけで待ち受け、許すパス・model の固定・キーの付け替えをして LLM へ送る
//	LLM_ROLE=service  外の MCP・OpenTelemetry の後ろの中継（種類は SVC_KIND）。ソケットだけで待ち受け、
//	                  種類ごとの規則（service.go の policies）で通すものを絞り、鍵を付けて送る（前の中継は LLM と同じ front）
type role struct {
	front bool
	cfg   Config
	svc   *ServiceConfig // LLM_ROLE=service のときだけ
}

// roleFromEnv は、LLM_ROLE から役割を決める（後ろなら configFromEnv の設定も読む）。
func roleFromEnv(lookup func(string) (string, bool)) (role, error) {
	switch v, _ := lookup("LLM_ROLE"); v {
	case "front":
		return role{front: true}, nil
	case "back":
		cfg, err := configFromEnv(lookup)
		return role{cfg: cfg}, err
	case "service":
		cfg, err := serviceConfigFromEnv(lookup)
		return role{svc: &cfg}, err
	default:
		return role{}, fmt.Errorf("LLM_ROLE must be front, back or service, not %q", v)
	}
}
