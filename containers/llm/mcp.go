// 外の MCP（Streamable HTTP）の後ろの中継（LLM_ROLE=mcp）。前の中継は LLM と同じ（front.go）。
// 設定の URL のパスへの POST・GET・DELETE だけを、設定の上流へ送る。エージェントの Authorization は捨て、
// トークンのファイルがあれば Bearer で付ける。上流の 401 はエージェントに渡さない（柵の中でサインインを始めさせない）。

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
)

// MCPConfig は、MCP の後ろの中継の設定（moatly が環境変数で渡す）。
type MCPConfig struct {
	Name       string    // moatly の設定での MCP の名前（案内の文に使う）
	Upstream   string    // scheme://host:port
	HostHeader string    // 上流に送る Host ヘッダー
	Path       string    // MCP のパス（設定の URL のパス）
	TokenFile  string    // トークンのファイル（無ければトークンを付けない）
	Log        io.Writer // 要求ごとの記録（メソッド・パス・状態の番号だけ。本文とトークンは書かない）。nil なら標準エラー
}

type mcpRelay struct {
	cfg   MCPConfig
	up    *url.URL
	proxy *httputil.ReverseProxy
	log   *log.Logger
}

// NewMCPHandler は、MCP の後ろの中継のハンドラーを作る。
func NewMCPHandler(cfg MCPConfig) http.Handler {
	up, _ := url.Parse(cfg.Upstream)
	r := &mcpRelay{cfg: cfg, up: up}
	// FlushInterval -1: SSE の応答を、イベントが届くたびに流す（溜めない）
	r.proxy = &httputil.ReverseProxy{Rewrite: r.rewrite, ModifyResponse: r.modifyResponse, ErrorHandler: r.proxyError, FlushInterval: -1}
	out := cfg.Log
	if out == nil {
		out = os.Stderr
	}
	r.log = log.New(out, "moatly-mcp: ", log.LstdFlags)
	return r
}

// mcpMethods は、通すメソッド（Streamable HTTP の範囲）。
var mcpMethods = []string{http.MethodPost, http.MethodGet, http.MethodDelete}

func (r *mcpRelay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	sw := &statusWriter{ResponseWriter: w}
	r.serve(sw, req)
	r.log.Printf("%s %s %d", req.Method, req.URL.Path, sw.code)
}

// serve は、要求を中継するか拒む。
func (r *mcpRelay) serve(w http.ResponseWriter, req *http.Request) {
	if req.URL.Path != r.cfg.Path || !slices.Contains(mcpMethods, req.Method) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if req.ContentLength > maxBody {
		http.Error(w, "request body is too large", http.StatusRequestEntityTooLarge)
		return
	}
	token, err := readSecret(r.cfg.TokenFile)
	if err != nil {
		http.Error(w, "the relay's token for this MCP server is not usable", http.StatusInternalServerError)
		return
	}
	// 長さを書かない本文（chunked）も上限で切る（本文は溜めずに流す）
	req.Body = http.MaxBytesReader(w, req.Body, maxBody)
	r.proxy.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), keyCtx{}, token)))
}

func (r *mcpRelay) rewrite(pr *httputil.ProxyRequest) {
	pr.Out.URL = &url.URL{Scheme: r.up.Scheme, Host: r.up.Host, Path: r.cfg.Path}
	pr.Out.Host = r.cfg.HostHeader
	// エージェントのヘッダーは、Streamable HTTP に要るものだけを残す（Authorization・Cookie などは捨てる）
	h := http.Header{}
	for _, k := range mcpHeaders {
		if v := pr.In.Header.Values(k); len(v) > 0 {
			h[k] = v
		}
	}
	// 圧縮させない（SSE の応答を溜めずに流すため）
	h.Set("Accept-Encoding", "identity")
	if t, _ := pr.In.Context().Value(keyCtx{}).(string); t != "" {
		h.Set("Authorization", "Bearer "+t)
	}
	pr.Out.Header = h
}

// mcpHeaders は、エージェントから上流へ送るヘッダー（正規化した名前）。
var mcpHeaders = []string{"Content-Type", "Accept", "Mcp-Session-Id", "Mcp-Protocol-Version", "Last-Event-Id"}

// errNeedsLogin は、上流が 401（サインインかトークンが要る）を返したこと。
var errNeedsLogin = errors.New("the MCP server needs a sign-in")

// modifyResponse は、上流の応答をエージェントに渡す前に整える。
// サインインを促すもの（WWW-Authenticate）と Cookie は渡さない（エージェントが柵の中でサインインを始めないように）。
// 401 は、そのまま渡さずに errNeedsLogin にする（proxyError が moatly mcp login を案内する）。
func (r *mcpRelay) modifyResponse(resp *http.Response) error {
	resp.Header.Del("WWW-Authenticate")
	resp.Header.Del("Set-Cookie")
	if resp.StatusCode == http.StatusUnauthorized {
		return errNeedsLogin
	}
	return nil
}

// proxyError は、上流に届かない・上流が 401 を返したときの応答。401 は返さない（502 にする）。
func (r *mcpRelay) proxyError(w http.ResponseWriter, _ *http.Request, err error) {
	if errors.Is(err, errNeedsLogin) {
		http.Error(w, fmt.Sprintf("moatly: the MCP server %q needs a sign-in or a token. "+
			"A person must run `moatly mcp login %s` on the host (outside the sandbox).", r.cfg.Name, r.cfg.Name), http.StatusBadGateway)
		return
	}
	http.Error(w, "moatly: cannot reach the MCP server", http.StatusBadGateway)
}
