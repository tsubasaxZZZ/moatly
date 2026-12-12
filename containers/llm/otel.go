// OpenTelemetry（OTLP/HTTP）の後ろの中継（LLM_ROLE=otel）。前の中継は LLM と同じ（front.go）。
// POST の /v1/<信号>（設定の signals にあるもの）だけを、上流の <基点のパス>/v1/<信号> へ送る。
// エージェントの Authorization などは捨て、設定の headers と、認証のファイル（moatly login otel が置く）を付ける。

package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
)

// AuthFile は、OpenTelemetry の送り先の認証（LLM_ROLE=otel だけ）。moatly は <data>/otel/ を /run/secrets/otel に
// 読み取り専用でマウントする（internal/launch の OTelAuthTarget）。中身は Authorization の値（Basic … か Bearer …）。要求のたびに読む。
const AuthFile = "/run/secrets/otel/auth"

// OTelConfig は、OpenTelemetry の後ろの中継の設定（moatly が環境変数で渡す）。
type OTelConfig struct {
	Upstream   string            // scheme://host:port
	HostHeader string            // 上流に送る Host ヘッダー
	Path       string            // 基点のパス（設定の endpoint のパス。空でもよい）
	Signals    []string          // 通す信号（traces・metrics・logs）
	Headers    map[string]string // 上流に付けるヘッダー（設定の otel.headers）
	AuthFile   string            // 認証のファイル（Basic … か Bearer …。無ければ付けない）
	Log        io.Writer         // 要求ごとの記録。nil なら標準エラー
}

// otelMaxBody は、受け付ける本文の大きさの上限（OTLP の 1 回の送信の目安より十分に大きく）。
const otelMaxBody = 16 << 20

type otelRelay struct {
	cfg   OTelConfig
	up    *url.URL
	proxy *httputil.ReverseProxy
	log   *log.Logger
}

// NewOTelHandler は、OpenTelemetry の後ろの中継のハンドラーを作る。
func NewOTelHandler(cfg OTelConfig) http.Handler {
	up, _ := url.Parse(cfg.Upstream)
	r := &otelRelay{cfg: cfg, up: up}
	r.proxy = &httputil.ReverseProxy{Rewrite: r.rewrite, ModifyResponse: dropAuthHeaders}
	out := cfg.Log
	if out == nil {
		out = os.Stderr
	}
	r.log = log.New(out, "moatly-otel: ", log.LstdFlags)
	return r
}

// ServeHTTP は、要求を中継するか拒み、メソッド・パス・状態の番号だけを記録する（本文と秘密は書かない）。
func (r *otelRelay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	sw := &statusWriter{ResponseWriter: w}
	r.serve(sw, req)
	r.log.Printf("%s %s %d", req.Method, req.URL.Path, sw.code)
}

// serve は、要求を中継するか拒む。
func (r *otelRelay) serve(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost || !r.allowed(req.URL.Path) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if req.ContentLength > otelMaxBody {
		http.Error(w, "request body is too large", http.StatusRequestEntityTooLarge)
		return
	}
	auth, err := readAuth(r.cfg.AuthFile)
	if err != nil {
		http.Error(w, "the relay's credentials for the OpenTelemetry endpoint are not usable", http.StatusInternalServerError)
		return
	}
	// 長さを書かない本文（chunked）も上限で切る
	req.Body = http.MaxBytesReader(w, req.Body, otelMaxBody)
	r.proxy.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), keyCtx{}, auth)))
}

// allowed は、エージェントの要求のパスが、通す信号の /v1/<信号> か。
func (r *otelRelay) allowed(path string) bool {
	signal, ok := strings.CutPrefix(path, "/v1/")
	return ok && slices.Contains(r.cfg.Signals, signal)
}

// otelHeaders は、エージェントから上流へ送るヘッダー（本文の形を伝えるものだけ）。
var otelHeaders = []string{"Content-Type", "Content-Encoding", "Accept"}

func (r *otelRelay) rewrite(pr *httputil.ProxyRequest) {
	pr.Out.URL = &url.URL{Scheme: r.up.Scheme, Host: r.up.Host, Path: r.cfg.Path + pr.In.URL.Path}
	pr.Out.Host = r.cfg.HostHeader
	h := http.Header{}
	for _, k := range otelHeaders {
		if v := pr.In.Header.Values(k); len(v) > 0 {
			h[k] = v
		}
	}
	for k, v := range r.cfg.Headers {
		h.Set(k, v)
	}
	if a, _ := pr.In.Context().Value(keyCtx{}).(string); a != "" {
		h.Set("Authorization", a)
	}
	pr.Out.Header = h
}

// dropAuthHeaders は、上流の応答から、サインインを促すもの（WWW-Authenticate）と Cookie を除く。
func dropAuthHeaders(resp *http.Response) error {
	resp.Header.Del("WWW-Authenticate")
	resp.Header.Del("Set-Cookie")
	return nil
}

// readAuth は、認証のファイル path を読む（要求のたびに呼ぶ）。無ければ空（付けない）。
// 中身は「Basic <トークン>」か「Bearer <トークン>」の 1 行だけ（ヘッダーを差し込ませない）。
func readAuth(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	a := strings.TrimRight(string(b), "\r\n")
	scheme, token, _ := strings.Cut(a, " ")
	if (scheme != "Basic" && scheme != "Bearer") || token == "" || !validKey.MatchString(token) {
		return "", errBadSecret
	}
	return a, nil
}
