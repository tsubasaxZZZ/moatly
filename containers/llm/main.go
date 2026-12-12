package main

import (
	"encoding/json"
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

// TokenFile は、MCP のトークンの場所（LLM_ROLE=mcp だけ）。moatly は <data>/mcp/<URL のハッシュ>/ を
// /run/secrets/mcp に読み取り専用でマウントする（internal/launch の MCPTokenTarget）。要求のたびに読む。
const TokenFile = "/run/secrets/mcp/token"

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

// mcpConfigFromEnv は、MCP の後ろの中継の設定を環境変数から作る。
//
//	MCP_NAME         moatly の設定での名前（401 のときの案内に使う）
//	MCP_UPSTREAM     宛先の scheme://host:port
//	MCP_HOST_HEADER  宛先に送る Host ヘッダー
//	MCP_PATH         通すパス（設定の URL のパス）
func mcpConfigFromEnv(lookup func(string) (string, bool)) (MCPConfig, error) {
	cfg := MCPConfig{TokenFile: TokenFile}
	for _, f := range []struct {
		name string
		to   *string
	}{
		{"MCP_NAME", &cfg.Name},
		{"MCP_UPSTREAM", &cfg.Upstream},
		{"MCP_HOST_HEADER", &cfg.HostHeader},
		{"MCP_PATH", &cfg.Path},
	} {
		v, ok := lookup(f.name)
		if !ok || v == "" {
			return MCPConfig{}, fmt.Errorf("%s is not set", f.name)
		}
		*f.to = v
	}
	return cfg, nil
}

// otelConfigFromEnv は、OpenTelemetry の後ろの中継の設定を環境変数から作る。
//
//	OTEL_UPSTREAM     宛先の scheme://host:port
//	OTEL_HOST_HEADER  宛先に送る Host ヘッダー
//	OTEL_PATH         基点のパス（設定の endpoint のパス。空でもよい）
//	OTEL_SIGNALS      通す信号をカンマでつないだもの（traces・metrics・logs）
//	OTEL_HEADERS      上流に付けるヘッダー（JSON のオブジェクト。無いか空なら付けない）
func otelConfigFromEnv(lookup func(string) (string, bool)) (OTelConfig, error) {
	cfg := OTelConfig{AuthFile: AuthFile}
	for _, f := range []struct {
		name  string
		to    *string
		empty bool
	}{
		{"OTEL_UPSTREAM", &cfg.Upstream, false},
		{"OTEL_HOST_HEADER", &cfg.HostHeader, false},
		{"OTEL_PATH", &cfg.Path, true},
	} {
		v, ok := lookup(f.name)
		if !ok || (v == "" && !f.empty) {
			return OTelConfig{}, fmt.Errorf("%s is not set", f.name)
		}
		*f.to = v
	}
	signals, _ := lookup("OTEL_SIGNALS")
	if signals == "" {
		return OTelConfig{}, fmt.Errorf("OTEL_SIGNALS is not set")
	}
	for _, s := range strings.Split(signals, ",") {
		if s != "traces" && s != "metrics" && s != "logs" {
			return OTelConfig{}, fmt.Errorf("OTEL_SIGNALS: unknown signal %q", s)
		}
		cfg.Signals = append(cfg.Signals, s)
	}
	if h, _ := lookup("OTEL_HEADERS"); h != "" {
		if err := json.Unmarshal([]byte(h), &cfg.Headers); err != nil {
			return OTelConfig{}, fmt.Errorf("OTEL_HEADERS: %w", err)
		}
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
	if r.otel != nil {
		h = NewOTelHandler(*r.otel)
	} else if r.mcp != nil {
		h = NewMCPHandler(*r.mcp)
	} else if h, err = NewHandler(r.cfg); err != nil {
		log.Fatalf("moatly-llm: %v", err)
	}
	l, err := ListenSocket(SocketFile)
	if err != nil {
		log.Fatalf("moatly-llm: %v", err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 30 * time.Second}
	if r.otel != nil {
		log.Printf("moatly-llm: relaying %s to the OpenTelemetry endpoint %s%s (%s)", SocketFile, r.otel.Upstream, r.otel.Path, strings.Join(r.otel.Signals, ", "))
	} else if r.mcp != nil {
		log.Printf("moatly-llm: relaying %s to the MCP server %s (%s%s)", SocketFile, r.mcp.Name, r.mcp.Upstream, r.mcp.Path)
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
//	LLM_ROLE=mcp    外の MCP の後ろの中継。ソケットだけで待ち受け、設定の URL のパスだけを通し、トークンを付け替えて MCP のサーバーへ送る
//	                （前の中継は LLM と同じ front。ソケットのボリュームを MCP の URL ごとに分ける）
//	LLM_ROLE=otel   OpenTelemetry の後ろの中継。ソケットだけで待ち受け、POST の /v1/<信号> だけを通し、
//	                設定のヘッダーと認証を付けて OTLP/HTTP の受け手へ送る（前の中継は LLM と同じ front）
type role struct {
	front bool
	cfg   Config
	mcp   *MCPConfig  // LLM_ROLE=mcp のときだけ
	otel  *OTelConfig // LLM_ROLE=otel のときだけ
}

// roleFromEnv は、LLM_ROLE から役割を決める（後ろなら configFromEnv の設定も読む）。
func roleFromEnv(lookup func(string) (string, bool)) (role, error) {
	switch v, _ := lookup("LLM_ROLE"); v {
	case "front":
		return role{front: true}, nil
	case "back":
		cfg, err := configFromEnv(lookup)
		return role{cfg: cfg}, err
	case "mcp":
		cfg, err := mcpConfigFromEnv(lookup)
		return role{mcp: &cfg}, err
	case "otel":
		cfg, err := otelConfigFromEnv(lookup)
		return role{otel: &cfg}, err
	default:
		return role{}, fmt.Errorf("LLM_ROLE must be front, back, mcp or otel, not %q", v)
	}
}
