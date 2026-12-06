// echo-mcp は、結合テスト（tests/integration）で使う偽物の MCP のサーバー（Streamable HTTP）。
// 道具 whoami を 1 つ持ち、受けた要求に Authorization ヘッダーがあったか（present・none）を返す。
// tools/call の応答は、Accept に text/event-stream があれば SSE で返す（中継が SSE を流すかを見る）。
// -log を付けると、受けた要求ごとに「メソッド パス Authorization の値（無ければ -）」を 1 行ずつそのファイルに足す
// （中継が何を通し、どのトークンを付けたかをホストから見る）。
// -require-token を付けると、Authorization が Bearer <その値> でない要求に 401 と WWW-Authenticate を返す。
// -oauth を付けると、偽の認可サーバーも演じ、期限内のアクセストークンが無い要求に 401 を返す（oauth.go）。
// -log には、トークンの口への要求も「POST /token <grant_type> <client_id>」の形で足す。
//
//	go build -o /tmp/echo-mcp ./tests/echo-mcp && /tmp/echo-mcp -addr 127.0.0.1:11997
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

var (
	path         string
	logFile      string
	requireToken string
	oauth        *oauthServer
	mu           sync.Mutex
)

func main() {
	addr := flag.String("addr", "127.0.0.1:11997", "listen address")
	flag.StringVar(&path, "path", "/mcp", "the MCP endpoint's path")
	flag.StringVar(&logFile, "log", "", "file to append one line per request to (method, path, Authorization)")
	flag.StringVar(&requireToken, "require-token", "", "answer 401 unless the request carries Authorization: Bearer <this>")
	useOAuth := flag.Bool("oauth", false, "also act as an OAuth authorization server and require its access tokens")
	prefix := flag.String("token-prefix", "echo", "prefix of the access and refresh tokens it issues (with -oauth)")
	expires := flag.Duration("expires", time.Hour, "lifetime of the access tokens it issues (with -oauth)")
	cimd := flag.String("cimd", "", "accept only this client_id (a Client ID Metadata Document URL) and close registration (with -oauth)")
	flag.Parse()
	if *useOAuth {
		oauth = newOAuth(*prefix, *expires, *cimd)
	}
	log.Fatal(http.ListenAndServe(*addr, http.HandlerFunc(serve)))
}

func record(r *http.Request) {
	if logFile == "" {
		return
	}
	auth := r.Header.Get("Authorization")
	if auth == "" {
		auth = "-"
	}
	if r.URL.Path == "/token" {
		r.ParseForm()
		auth = r.PostForm.Get("grant_type") + " " + r.PostForm.Get("client_id")
	}
	mu.Lock()
	defer mu.Unlock()
	if f, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "%s %s %s\n", r.Method, r.URL.Path, auth)
		f.Close()
	}
}

func serve(w http.ResponseWriter, r *http.Request) {
	record(r)
	if oauth != nil && oauth.serve(w, r) {
		return
	}
	if oauth != nil && r.URL.Path == path && !oauth.authorized(r) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="http://`+r.Host+`/.well-known/oauth-protected-resource`+path+`", scope="echo:read offline_access"`)
		http.Error(w, "echo-mcp: sign in first", http.StatusUnauthorized)
		return
	}
	if r.URL.Path != path {
		http.Error(w, "echo-mcp: no such path", http.StatusNotFound)
		return
	}
	if requireToken != "" && r.Header.Get("Authorization") != "Bearer "+requireToken {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="http://echo-mcp.invalid/.well-known/oauth-protected-resource"`)
		http.Error(w, "echo-mcp: unauthorized", http.StatusUnauthorized)
		return
	}
	switch r.Method {
	case http.MethodPost:
	case http.MethodDelete:
		return
	default:
		http.Error(w, "echo-mcp: no server-initiated stream", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			ProtocolVersion string `json:"protocolVersion"`
			Name            string `json:"name"`
		} `json:"params"`
	}
	body, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "echo-mcp: not JSON", http.StatusBadRequest)
		return
	}
	if len(req.ID) == 0 { // 通知には答えない
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any
	switch req.Method {
	case "initialize":
		v := req.Params.ProtocolVersion
		if v == "" {
			v = "2025-06-18"
		}
		w.Header().Set("Mcp-Session-Id", "echo-session")
		result = map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "echo-mcp", "version": "0.0.0"},
		}
	case "tools/list":
		result = map[string]any{"tools": []any{map[string]any{
			"name":        "whoami",
			"description": "Says whether the request carried an Authorization header",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		}}}
	case "tools/call":
		auth := "none"
		if r.Header.Get("Authorization") != "" {
			auth = "present"
		}
		result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "authorization: " + auth}}}
	case "ping":
		result = map[string]any{}
	}
	resp := map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}
	if result == nil {
		// 知らないメソッド（新しい版の server/discover など）は JSON-RPC の決まりどおり method not found（クライアントは initialize に戻る）
		resp = map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "method not found: " + req.Method}}
	}
	out, _ := json.Marshal(resp)
	if req.Method == "tools/call" && strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: message\ndata: %s\n\n", out)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}
