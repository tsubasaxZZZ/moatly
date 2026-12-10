// moatly-llm は、柵の中のエージェントと LLM のあいだの中継。
// 推論に要るパスとメソッドだけを通し、本文の model を設定の値に書き換え、LLM のサーバーに外を取りに行かせる入力を拒む。
// API キーはこの中継だけが持ち、エージェントの Authorization は捨てて付け替える。
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Config は中継の設定（moatly が環境変数で渡す）。
type Config struct {
	Mode       string // ollama | openai
	Upstream   string // scheme://host:port
	HostHeader string // 上流に送る Host ヘッダー
	Prefix     string // OpenAI 互換の API のパス（例 /v1）
	Model      string // 上流に送る model
	KeyFile    string // API キーのファイル（無ければキーを付けない）
	// InsecureSkipVerify は、https の上流の証明書を確かめない（llm.insecure_skip_verify。人が設定ファイルに書く）
	InsecureSkipVerify bool
	// CAFile は、https の上流の証明書を確かめるのに、イメージの CA の一覧に加えて使う CA の PEM のファイル（llm.ca_file。無ければ空）
	CAFile string
	Log    io.Writer // 要求ごとの記録（メソッド・パス・状態の番号・拒んだ理由だけ。本文とキーは書かない）。nil なら標準エラー
}

// route は、通す要求 1 つ（エージェントから見たパス → 上流のパス）。
type route struct {
	method string
	path   string // 上流のパス
	body   bool   // 本文の JSON を読み、model を書き換える
}

// maxBody は、受け付ける本文の大きさの上限（画像を base64 で含められるように大きめ）。
const maxBody = 50 << 20

type relay struct {
	cfg    Config
	routes map[string]route
	proxy  *httputil.ReverseProxy
	up     *url.URL
	log    *log.Logger
}

// NewHandler は中継のハンドラーを作る。
func NewHandler(cfg Config) (http.Handler, error) {
	up, err := url.Parse(cfg.Upstream)
	if err != nil {
		return nil, err
	}
	r := &relay{cfg: cfg, up: up, routes: map[string]route{
		"/v1/models":           {http.MethodGet, cfg.Prefix + "/models", false},
		"/v1/chat/completions": {http.MethodPost, cfg.Prefix + "/chat/completions", true},
	}}
	if cfg.Mode == "ollama" {
		r.routes["/api/version"] = route{http.MethodGet, "/api/version", false}
		r.routes["/api/tags"] = route{http.MethodGet, "/api/tags", false}
		r.routes["/api/show"] = route{http.MethodPost, "/api/show", true}
		r.routes["/api/chat"] = route{http.MethodPost, "/api/chat", true}
	}
	r.proxy = &httputil.ReverseProxy{Rewrite: r.rewrite}
	tlsConfig, err := upstreamTLS(cfg)
	if err != nil {
		return nil, err
	}
	if tlsConfig != nil {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.TLSClientConfig = tlsConfig
		r.proxy.Transport = t
	}
	out := cfg.Log
	if out == nil {
		out = os.Stderr
	}
	r.log = log.New(out, "moatly-llm: ", log.LstdFlags)
	return r, nil
}

// upstreamTLS は、https の上流の証明書の確かめ方（docs/adr/0032）。どちらの設定も無ければ nil（イメージの CA の一覧で確かめる）。
//   - InsecureSkipVerify: 確かめない。人が設定ファイルで選んだときだけ。承認した URL の相手が本物かを確かめない
//   - CAFile: イメージの CA の一覧に、このファイルの CA を足して確かめる
func upstreamTLS(cfg Config) (*tls.Config, error) {
	if cfg.InsecureSkipVerify {
		return &tls.Config{InsecureSkipVerify: true}, nil //nolint:gosec // 利用者が選んだ設定
	}
	if cfg.CAFile == "" {
		return nil, nil
	}
	pem, err := os.ReadFile(cfg.CAFile)
	if err != nil {
		return nil, err
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("no certificate in the CA file %s (llm.ca_file)", cfg.CAFile)
	}
	return &tls.Config{RootCAs: pool}, nil
}

// statusWriter は、応答の状態の番号を覚える（記録のため）。Unwrap で元の書き手を返すので、ストリーミングの Flush は効く。
type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (r *relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	sw := &statusWriter{ResponseWriter: w}
	reason := r.serve(sw, req)
	line := fmt.Sprintf("%s %s %d", req.Method, req.URL.Path, sw.code)
	if reason != "" {
		line += " " + reason
	}
	r.log.Print(line)
}

// serve は要求を中継するか拒む。拒んだら、その理由（記録に書く。本文とキーは含めない）を返す。
func (r *relay) serve(w http.ResponseWriter, req *http.Request) string {
	rt, ok := r.routes[req.URL.Path]
	if !ok || req.Method != rt.method {
		http.Error(w, "forbidden", http.StatusForbidden)
		return ""
	}
	key, err := r.key()
	if err != nil {
		http.Error(w, "the relay's API key is not usable", http.StatusInternalServerError)
		return err.Error()
	}
	if rt.body {
		body, code, err := r.body(w, req)
		if err != nil {
			http.Error(w, err.Error(), code)
			return err.Error()
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
	} else {
		req.Body = http.NoBody
		req.ContentLength = 0
	}
	r.proxy.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), keyCtx{}, key)))
	return ""
}

type keyCtx struct{}

// body は、本文を JSON のオブジェクトとして読み、model を設定の値に書き換えた本文を返す。
// 読めなければ 400、大きすぎれば 413 の番号とエラーを返す。
func (r *relay) body(w http.ResponseWriter, req *http.Request) ([]byte, int, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, req.Body, maxBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, http.StatusRequestEntityTooLarge, errors.New("request body is too large")
		}
		return nil, http.StatusBadRequest, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // 数を丸めない
	var m map[string]any
	if err := dec.Decode(&m); err != nil || m == nil || dec.More() {
		return nil, http.StatusBadRequest, errors.New("request body must be one JSON object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, http.StatusBadRequest, errors.New("request body must be one JSON object")
	}
	if req.URL.Path != "/api/show" {
		if err := checkChat(m); err != nil {
			return nil, http.StatusBadRequest, err
		}
	}
	m["model"] = r.cfg.Model
	if _, ok := m["name"]; ok && req.URL.Path == "/api/show" {
		m["name"] = r.cfg.Model // Ollama の古い形
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, http.StatusBadRequest, err
	}
	return bytes.TrimRight(out.Bytes(), "\n"), 0, nil
}

// validKey は、API キーとして受け付ける文字（ヘッダーを差し込ませない）。
var validKey = regexp.MustCompile(`^[A-Za-z0-9._~+/=:-]*$`)

// key は、API キーのファイルを読む（要求のたびに読むので、moatly login llm で置き直せば次の要求から変わる）。
// ファイルが無ければ空（キーを付けない）。
func (r *relay) key() (string, error) {
	k, err := readSecret(r.cfg.KeyFile)
	if errors.Is(err, errBadSecret) {
		return "", errors.New("the API key contains characters that are not allowed")
	}
	return k, err
}

// errBadSecret は、秘密のファイルに、ヘッダーに入れられない文字があること。
var errBadSecret = errors.New("the secret contains characters that are not allowed")

// readSecret は、秘密（API キー・MCP のトークン）のファイル path を読む。要求のたびに呼ぶので、置き直せば次の要求から変わる。
// path が空か、ファイルが無ければ空（付けない）。末尾の改行は除く。
func readSecret(path string) (string, error) {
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
	k := strings.TrimRight(string(b), "\r\n")
	if !validKey.MatchString(k) {
		return "", errBadSecret
	}
	return k, nil
}

func (r *relay) rewrite(pr *httputil.ProxyRequest) {
	rt := r.routes[pr.In.URL.Path]
	pr.Out.URL = &url.URL{Scheme: r.up.Scheme, Host: r.up.Host, Path: rt.path}
	pr.Out.Host = r.cfg.HostHeader
	// エージェントのヘッダーは、本文の形を伝えるものだけを残す（Authorization・Cookie などは捨てる）
	h := http.Header{}
	for _, k := range []string{"Content-Type", "Accept"} {
		if v := pr.In.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	// 圧縮させない（ストリーミングの応答を溜めずに流すため）
	h.Set("Accept-Encoding", "identity")
	if k, _ := pr.In.Context().Value(keyCtx{}).(string); k != "" {
		h.Set("Authorization", "Bearer "+k)
	}
	pr.Out.Header = h
}

// deniedFields は、拒む本文の項目。LLM のサーバーに外を検索させる・設定と別のモデルへ切り替えさせるもの。
var deniedFields = []string{"web_search_options", "plugins", "models"}

// allowedParts は、通す内容の部品の type。file など、サーバーにファイルや URL を取りに行かせうるものは入れない。
var allowedParts = []string{"text", "image_url", "input_audio", "refusal"}

// checkChat は、会話の本文に、LLM のサーバーに外を取りに行かせる入力が無いかを確かめる。
func checkChat(m map[string]any) error {
	for _, f := range deniedFields {
		if _, ok := m[f]; ok {
			return fmt.Errorf("%q is not allowed through moatly", f)
		}
	}
	if tools, ok := m["tools"]; ok && tools != nil {
		list, ok := tools.([]any)
		if !ok {
			return errors.New(`"tools" must be a list`)
		}
		for _, t := range list {
			if obj, _ := t.(map[string]any); obj == nil || obj["type"] != "function" {
				return errors.New(`only tools of type "function" are allowed through moatly`)
			}
		}
	}
	msgs, ok := m["messages"]
	if !ok || msgs == nil {
		return nil
	}
	list, ok := msgs.([]any)
	if !ok {
		return errors.New(`"messages" must be a list`)
	}
	for _, msg := range list {
		obj, _ := msg.(map[string]any)
		if obj == nil {
			return errors.New("each message must be an object")
		}
		parts, ok := obj["content"].([]any)
		if !ok {
			continue // 文字列か null（Ollama の images は base64 で、サーバーは取りに行かない）
		}
		for _, p := range parts {
			if err := checkPart(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkPart は、内容の部品 1 つを確かめる。画像は data: の URL（中身を本文に含めたもの）だけを通す。
func checkPart(p any) error {
	obj, _ := p.(map[string]any)
	typ, _ := obj["type"].(string)
	if !slices.Contains(allowedParts, typ) {
		return fmt.Errorf("content of type %q is not allowed through moatly", typ)
	}
	if typ != "image_url" {
		return nil
	}
	img, _ := obj["image_url"].(map[string]any)
	u, _ := img["url"].(string)
	if !strings.HasPrefix(strings.ToLower(u), "data:") {
		return errors.New("image_url must be a data: URL (moatly does not let the LLM server fetch URLs)")
	}
	return nil
}
