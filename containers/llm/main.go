package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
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
	h, err := NewHandler(r.cfg)
	if err != nil {
		log.Fatalf("moatly-llm: %v", err)
	}
	l, err := ListenSocket(SocketFile)
	if err != nil {
		log.Fatalf("moatly-llm: %v", err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 30 * time.Second}
	log.Printf("moatly-llm: relaying %s to %s (%s, model %s)", SocketFile, r.cfg.Upstream, r.cfg.Mode, r.cfg.Model)
	log.Fatal(srv.Serve(l))
}

// role は、この中継の役割と、後ろの中継の設定。
//
//	LLM_ROLE=front  前の中継。エージェントの内側のネットワークで :11434 を受け、ソケットへ流すだけ（キー・宛先を持たない）
//	LLM_ROLE=back   後ろの中継。ソケットだけで待ち受け、許すパス・model の固定・キーの付け替えをして LLM へ送る
type role struct {
	front bool
	cfg   Config
}

// roleFromEnv は、LLM_ROLE から役割を決める（後ろなら configFromEnv の設定も読む）。
func roleFromEnv(lookup func(string) (string, bool)) (role, error) {
	switch v, _ := lookup("LLM_ROLE"); v {
	case "front":
		return role{front: true}, nil
	case "back":
		cfg, err := configFromEnv(lookup)
		return role{cfg: cfg}, err
	default:
		return role{}, fmt.Errorf("LLM_ROLE must be front or back, not %q", v)
	}
}
