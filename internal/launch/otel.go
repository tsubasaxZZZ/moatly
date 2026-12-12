package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// OTelRelay は、OpenTelemetry の中継（前 moatly-otel-<Hash>・後ろ moatly-otelup-<Hash>）の宛先。
type OTelRelay struct {
	URL        string            // 設定に書いた endpoint
	Upstream   string            // scheme://host:port（コンテナから見た宛先）
	HostHeader string            // 宛先に送る Host ヘッダー
	Path       string            // 基点のパス
	Signals    []string          // 通す信号
	Headers    map[string]string // 上流に付けるヘッダー（秘密でないもの）
	HostAccess bool              // このマシンの送り先（コンテナからホストに届く必要がある）
	// CaptureContent は、エージェントに中身も span に入れさせる（中継には渡さない）
	CaptureContent bool
}

// OTelRelayFor は、OpenTelemetry の中継の宛先を決める。hostName はコンテナからホストを指す名前。
func OTelRelayFor(o config.ResolvedOTel, hostName string) OTelRelay {
	up := upstreamFor(o.Endpoint, hostName)
	return OTelRelay{URL: o.URL, Upstream: up.origin, HostHeader: up.hostHeader, Path: o.Endpoint.Path, Signals: o.Signals,
		Headers: o.Headers, HostAccess: up.hostAccess, CaptureContent: o.CaptureContent}
}

// Env は後ろの中継のコンテナに渡す環境変数（containers/llm/main.go の otelConfigFromEnv が読む）。秘密は渡さない。
func (r OTelRelay) Env() map[string]string {
	headers := ""
	if len(r.Headers) > 0 {
		b, _ := json.Marshal(r.Headers) // 文字列の map なので失敗しない（キーの順に並ぶ）
		headers = string(b)
	}
	return map[string]string{
		"LLM_ROLE":         "otel",
		"OTEL_UPSTREAM":    r.Upstream,
		"OTEL_HOST_HEADER": r.HostHeader,
		"OTEL_PATH":        r.Path,
		"OTEL_SIGNALS":     strings.Join(r.Signals, ","),
		"OTEL_HEADERS":     headers,
	}
}

// Hash は、この中継の設定の中身（URL・signals・headers）のハッシュ（12 桁の 16 進）。
// 式: URL の行、signals=<カンマでつないだもの> の行、名前の順に並べた header=<名前>:<値> の行を改行でつないだものの
// SHA-256 の先頭 12 桁。設定が変われば別の中継になる（ほかの起動の中継を作り直さない）。秘密は入れない。
func (r OTelRelay) Hash() string {
	lines := []string{r.URL, "signals=" + strings.Join(r.Signals, ",")}
	names := make([]string, 0, len(r.Headers))
	for k := range r.Headers {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		lines = append(lines, "header="+k+":"+r.Headers[k])
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])[:12]
}

// OTelContainer は、OpenTelemetry の前の中継（エージェントの内側のネットワークにいる）のコンテナの名前。
func OTelContainer(hash string) string { return otelPrefix + hash }

// OTelBackContainer は、OpenTelemetry の後ろの中継（送り先に届くネットワークで、ソケットだけで待ち受ける）のコンテナの名前。
func OTelBackContainer(hash string) string { return otelBackPrefix + hash }

// OTelSocketVolume は、OpenTelemetry の前と後ろの中継をつなぐソケットの名前付きボリュームの名前。
func OTelSocketVolume(hash string) string { return otelSocketPrefix + hash }

// OTelAuthDir は、OpenTelemetry の送り先の認証のフォルダ（dataDir は DataDir）。後ろの中継には、このフォルダだけをマウントする。
func OTelAuthDir(dataDir string) string { return filepath.Join(dataDir, "otel") }

// OTelAuthPath は、認証のファイル（Authorization の値。Basic … か Bearer …）。moatly login otel が書く。
func OTelAuthPath(dataDir string) string { return filepath.Join(OTelAuthDir(dataDir), "auth") }

// OTelAuthTarget は、後ろの中継のコンテナの中で、認証のフォルダ（OTelAuthDir）をマウントする場所。
// 認証は OTelAuthTarget/auth（containers/llm/otel.go の AuthFile。要求のたびに読む）。
const OTelAuthTarget = "/run/secrets/otel"

// AgentEnv は、エージェント（goose）に渡す OpenTelemetry の環境変数。送り先は前の中継（goose が /v1/<信号> を足す）。
// 信号ごとの exporter は、signals にあれば otlp、無ければ none。秘密は渡さない。
func (r OTelRelay) AgentEnv() map[string]string {
	env := map[string]string{
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://" + OTelContainer(r.Hash()) + ":11434",
		"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
	}
	for _, s := range config.OTelSignals {
		v := "none"
		if slices.Contains(r.Signals, s) {
			v = "otlp"
		}
		env["OTEL_"+strings.ToUpper(s)+"_EXPORTER"] = v
	}
	if r.CaptureContent {
		env["OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT"] = "true"
	}
	return env
}

// otelService は、起動で用意する OpenTelemetry の中継と、その後ろの中継にマウントする認証のフォルダ。
type otelService struct {
	relay OTelRelay
	auth  sandbox.Mount
}

// otelAuth は、認証のフォルダ（<data>/otel。無ければ 0700 で作る）を後ろの中継にマウントする指定を返す。
// 認証がまだ無くてもマウントする（認証の要らない受け手もある。あとで moatly login otel で置いた認証も見える）。
// フォルダがシンボリックリンクなら止める。認証のファイルの権限が広すぎれば止める。
func otelAuth(stateDir string) (sandbox.Mount, error) {
	dir := OTelAuthDir(stateDir)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return sandbox.Mount{}, err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return sandbox.Mount{}, err
	}
	if di, err := os.Lstat(dir); err != nil || !di.IsDir() {
		return sandbox.Mount{}, fmt.Errorf("OpenTelemetry credentials folder %s must be a folder, not a symbolic link (remove it, then run moatly login otel)", dir)
	}
	mount := sandbox.Mount{Source: dir, Target: OTelAuthTarget, ReadOnly: true}
	p := OTelAuthPath(stateDir)
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return mount, nil
	}
	if err != nil {
		return sandbox.Mount{}, err
	}
	if !fi.Mode().IsRegular() {
		return sandbox.Mount{}, fmt.Errorf("OpenTelemetry credentials %s must be a regular file (not a link or folder)\nnext: remove it, then run moatly login otel", p)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return sandbox.Mount{}, fmt.Errorf("OpenTelemetry credentials %s can be read by other users\nnext: chmod 600 %s (or save them again: moatly login otel)", p, p)
	}
	return mount, nil
}

// OTelAuthStatus は、認証のファイル path の状態を、一覧（moatly config・doctor）に出す言い方で返す（中身は読まない。lstat だけ）。
// 使えない状態（権限が広い・ふつうのファイルでない・調べられない）なら ok は false。
func OTelAuthStatus(lstat func(string) (fs.FileInfo, error), path string) (status string, ok bool) {
	fi, err := lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "none", true
	case err != nil:
		return "unknown (" + err.Error() + ")", false
	case !fi.Mode().IsRegular():
		return "not a regular file (remove it, then run moatly login otel)", false
	case fi.Mode().Perm()&0o077 != 0:
		return fmt.Sprintf("set (mode %04o; run chmod 600 %s)", fi.Mode().Perm(), path), false
	}
	return "set", true
}
