// MCP と OpenTelemetry の後ろの中継（LLM_ROLE=service。種類は SVC_KIND）。前の中継は LLM と同じ（front.go）。
// 種類ごとの規則（通すメソッドとパス・送るヘッダー・本文の上限・鍵の付け方・401 の扱い）は、下の policies に書く。
// 規則は環境変数でも外のファイルでも変えられない。起動する側（moatly）から許す範囲を広げられないように（docs/adr/0035）。

package main

import (
	"context"
	"errors"
	"fmt"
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

// ServiceConfig は、後ろの中継（LLM_ROLE=service）の設定。規則は Kind で policies から選ぶ。
type ServiceConfig struct {
	Kind       string    // policies の種類（mcp | otel）
	Name       string    // moatly の設定での名前（mcp だけ。401 のときの案内に使う）
	Upstream   string    // scheme://host:port
	HostHeader string    // 上流に送る Host ヘッダー
	Path       string    // 設定の URL のパス（mcp は通すパス、otel は基点のパス。otel は空でもよい）
	SecretFile string    // 鍵のファイル（無ければ鍵を付けない）。環境変数から作るときは種類ごとの決まった場所
	Log        io.Writer // 要求ごとの記録（メソッド・パス・状態の番号だけ。本文と鍵は書かない）。nil なら標準エラー
}

// policy は、種類ごとの規則。
type policy struct {
	what    string   // 起動の記録に書く、送り先の呼び名
	named   bool     // SVC_NAME が要る
	methods []string // 通すメソッド
	// paths は、設定のパス base から、エージェントの要求で通すパスと、上流に送るパスを決める
	paths   func(base string) (agent, upstream string)
	headers []string // エージェントから上流へ送るヘッダー（正規化した名前）。ほかは捨てる
	// stream は、上流に圧縮させず（Accept-Encoding: identity）、応答を溜めずに流す（SSE のため）
	stream  bool
	maxBody int64 // 受け付ける本文の大きさの上限
	// secretFile は、鍵のファイルの決まった場所（moatly が鍵のフォルダを読み取り専用でマウントする）
	secretFile string
	// authorization は、鍵のファイルを読み（要求のたびに呼ぶ）、上流に付ける Authorization の値を返す（空なら付けない）
	authorization func(path string) (string, error)
	secretError   string // 鍵のファイルが使えないときの 500 の文
	// needsLogin は、上流の 401 を 502 に変えるときの文（name は設定の名前）。nil なら 401 をそのまま渡す
	needsLogin func(name string) string
	// unreachable は、上流に届かないときの 502 の文。空なら ReverseProxy の既定（本文なし）
	unreachable string
}

// otelMaxBody は、OpenTelemetry の本文の大きさの上限（OTLP の 1 回の送信の目安より十分に大きく）。
const otelMaxBody = 16 << 20

// policies は、種類ごとの規則。ここに無い種類では起動しない。
var policies = map[string]policy{
	// 外の MCP（Streamable HTTP）。設定の URL のパスへの POST・GET・DELETE だけを通す。
	// トークンには Bearer を付ける。上流の 401 はエージェントに渡さない（柵の中でサインインを始めさせない）
	"mcp": {
		what:    "MCP server",
		named:   true,
		methods: []string{http.MethodPost, http.MethodGet, http.MethodDelete},
		paths:   func(base string) (string, string) { return base, base },
		headers: []string{"Content-Type", "Accept", "Mcp-Session-Id", "Mcp-Protocol-Version", "Last-Event-Id"},
		stream:  true,
		maxBody: maxBody,
		// moatly は <data>/mcp/<URL のハッシュ>/ をマウントする（internal/launch の MCPTokenTarget）
		secretFile: "/run/secrets/mcp/token",
		authorization: func(path string) (string, error) {
			t, err := readSecret(path)
			if t == "" || err != nil {
				return "", err
			}
			return "Bearer " + t, nil
		},
		secretError: "the relay's token for this MCP server is not usable",
		needsLogin: func(name string) string {
			return fmt.Sprintf("moatly: the MCP server %q needs a sign-in or a token. "+
				"A person must run `moatly mcp login %s` on the host (outside the sandbox).", name, name)
		},
		unreachable: "moatly: cannot reach the MCP server",
	},
	// OpenTelemetry（OTLP/HTTP）。traces だけ: POST /v1/traces を、上流の <基点のパス>/v1/traces へ送る。
	// 鍵のファイルの中身（Basic … か Bearer …）を、そのまま Authorization に付ける。上流の 401 はそのまま渡す
	"otel": {
		what:    "OpenTelemetry endpoint",
		methods: []string{http.MethodPost},
		paths:   func(base string) (string, string) { return "/v1/traces", base + "/v1/traces" },
		headers: []string{"Content-Type", "Content-Encoding", "Accept"},
		maxBody: otelMaxBody,
		// moatly は <data>/otel/ をマウントする（internal/launch の OTelAuthTarget）。moatly login otel が置く
		secretFile:    "/run/secrets/otel/auth",
		authorization: readAuth,
		secretError:   "the relay's credentials for the OpenTelemetry endpoint are not usable",
	},
}

type serviceRelay struct {
	cfg      ServiceConfig
	p        policy
	up       *url.URL
	agent    string // エージェントの要求で通すパス
	upstream string // 上流に送るパス
	proxy    *httputil.ReverseProxy
	log      *log.Logger
}

// NewServiceHandler は、後ろの中継のハンドラーを作る。cfg.Kind は policies にある種類（serviceConfigFromEnv が確かめる）。
func NewServiceHandler(cfg ServiceConfig) http.Handler {
	up, _ := url.Parse(cfg.Upstream)
	r := &serviceRelay{cfg: cfg, p: policies[cfg.Kind], up: up}
	r.agent, r.upstream = r.p.paths(cfg.Path)
	r.proxy = &httputil.ReverseProxy{Rewrite: r.rewrite, ModifyResponse: r.modifyResponse}
	if r.p.stream {
		r.proxy.FlushInterval = -1 // SSE の応答を、イベントが届くたびに流す（溜めない）
	}
	if r.p.needsLogin != nil || r.p.unreachable != "" {
		r.proxy.ErrorHandler = r.proxyError
	}
	out := cfg.Log
	if out == nil {
		out = os.Stderr
	}
	r.log = log.New(out, "moatly-svc: ", log.LstdFlags)
	return r
}

// ServeHTTP は、要求を中継するか拒み、メソッド・パス・状態の番号だけを記録する（本文と鍵は書かない）。
func (r *serviceRelay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	sw := &statusWriter{ResponseWriter: w}
	r.serve(sw, req)
	r.log.Printf("%s %s %d", req.Method, req.URL.Path, sw.code)
}

// serve は、要求を中継するか拒む。
func (r *serviceRelay) serve(w http.ResponseWriter, req *http.Request) {
	if req.URL.Path != r.agent || !slices.Contains(r.p.methods, req.Method) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if req.ContentLength > r.p.maxBody {
		http.Error(w, "request body is too large", http.StatusRequestEntityTooLarge)
		return
	}
	auth, err := r.p.authorization(r.cfg.SecretFile)
	if err != nil {
		http.Error(w, r.p.secretError, http.StatusInternalServerError)
		return
	}
	// 長さを書かない本文（chunked）も上限で切る（本文は溜めずに流す）
	req.Body = http.MaxBytesReader(w, req.Body, r.p.maxBody)
	r.proxy.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), keyCtx{}, auth)))
}

func (r *serviceRelay) rewrite(pr *httputil.ProxyRequest) {
	pr.Out.URL = &url.URL{Scheme: r.up.Scheme, Host: r.up.Host, Path: r.upstream}
	pr.Out.Host = r.cfg.HostHeader
	// エージェントのヘッダーは、規則にあるものだけを残す（Authorization・Cookie などは捨てる）
	h := http.Header{}
	for _, k := range r.p.headers {
		if v := pr.In.Header.Values(k); len(v) > 0 {
			h[k] = v
		}
	}
	if r.p.stream {
		h.Set("Accept-Encoding", "identity")
	}
	if a, _ := pr.In.Context().Value(keyCtx{}).(string); a != "" {
		h.Set("Authorization", a)
	}
	pr.Out.Header = h
}

// errNeedsLogin は、上流が 401（サインインかトークンが要る）を返したこと。
var errNeedsLogin = errors.New("the service needs a sign-in")

// modifyResponse は、上流の応答をエージェントに渡す前に整える。
// サインインを促すもの（WWW-Authenticate）と Cookie は渡さない（エージェントが柵の中でサインインを始めないように）。
// 規則に needsLogin があれば、401 はそのまま渡さずに errNeedsLogin にする（proxyError が案内する）。
func (r *serviceRelay) modifyResponse(resp *http.Response) error {
	resp.Header.Del("WWW-Authenticate")
	resp.Header.Del("Set-Cookie")
	if r.p.needsLogin != nil && resp.StatusCode == http.StatusUnauthorized {
		return errNeedsLogin
	}
	return nil
}

// proxyError は、上流に届かない・上流が 401 を返したときの応答（502）。
func (r *serviceRelay) proxyError(w http.ResponseWriter, _ *http.Request, err error) {
	if errors.Is(err, errNeedsLogin) {
		http.Error(w, r.p.needsLogin(r.cfg.Name), http.StatusBadGateway)
		return
	}
	http.Error(w, r.p.unreachable, http.StatusBadGateway)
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
