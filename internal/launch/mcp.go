package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/mcpauth"
	"github.com/tsubasaxZZZ/moatly/internal/runtime"
	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// MCPRelay は、外の MCP の中継（前 moatly-mcp-<Hash>・後ろ moatly-mcpup-<Hash>）の宛先。
type MCPRelay struct {
	Name       string // 設定での名前
	URL        string // 設定に書いた URL（ハッシュとトークンの置き場所を決める）
	Upstream   string // scheme://host:port（コンテナから見た宛先）
	HostHeader string // 宛先に送る Host ヘッダー
	Path       string // 通すパス
	HostAccess bool   // このマシンの MCP（コンテナからホストに届く必要がある）
}

// MCPRelayFor は、MCP の中継の宛先を決める。hostName はコンテナからホストを指す名前。
func MCPRelayFor(m config.ResolvedMCP, hostName string) MCPRelay {
	up := upstreamFor(m.Endpoint, hostName)
	return MCPRelay{Name: m.Name, URL: m.URL, Upstream: up.origin, HostHeader: up.hostHeader, Path: m.Endpoint.Path, HostAccess: up.hostAccess}
}

// Env は後ろの中継のコンテナに渡す環境変数（containers/llm/main.go の mcpConfigFromEnv が読む）。トークンは渡さない。
func (r MCPRelay) Env() map[string]string {
	return map[string]string{
		"LLM_ROLE":        "mcp",
		"MCP_NAME":        r.Name,
		"MCP_UPSTREAM":    r.Upstream,
		"MCP_HOST_HEADER": r.HostHeader,
		"MCP_PATH":        r.Path,
	}
}

// Hash は、この中継の URL のハッシュ（MCPHash）。
func (r MCPRelay) Hash() string { return MCPHash(r.URL) }

// URI は、柵の中から見た前の中継の宛先（エージェントの設定に書く。トークンは含まない）。
// 前の中継は LLM と同じ :11434 で受ける。
func (r MCPRelay) URI() string { return "http://" + MCPContainer(r.Hash()) + ":11434" + r.Path }

// MCPHash は、MCP の URL（設定に書いたまま）の SHA-256 の先頭 12 桁の 16 進。
// 中継のコンテナ・ソケットのボリューム・トークンのフォルダの名前に使う（URL ごとに分ける）。
func MCPHash(url string) string {
	sum := sha256.Sum256([]byte(url))
	return hex.EncodeToString(sum[:])[:12]
}

// MCPContainer は、MCP の URL のハッシュ hash の前の中継（エージェントの内側のネットワークにいる）のコンテナの名前。
func MCPContainer(hash string) string { return mcpPrefix + hash }

// MCPBackContainer は、MCP の後ろの中継（MCP のサーバーに届くネットワークで、ソケットだけで待ち受ける）のコンテナの名前。
func MCPBackContainer(hash string) string { return mcpBackPrefix + hash }

// MCPSocketVolume は、MCP の前と後ろの中継をつなぐソケットの名前付きボリュームの名前。
func MCPSocketVolume(hash string) string { return mcpSocketPrefix + hash }

// MCPTokenDir は、MCP の URL ごとのトークンのフォルダ（dataDir は DataDir）。後ろの中継には、このフォルダだけをマウントする。
func MCPTokenDir(dataDir, url string) string { return filepath.Join(dataDir, "mcp", MCPHash(url)) }

// MCPTokenPath は、MCP の URL ごとのトークンのファイル。moatly mcp login <名前> --token が書く（OAuth では moatly が書き換える）。
func MCPTokenPath(dataDir, url string) string {
	return filepath.Join(MCPTokenDir(dataDir, url), "token")
}

// MCPTokenTarget は、MCP の後ろの中継のコンテナの中で、トークンのフォルダ（MCPTokenDir）をマウントする場所。
// トークンは MCPTokenTarget/token（containers/llm/main.go の TokenFile。要求のたびに読む）。
const MCPTokenTarget = "/run/secrets/mcp"

// mcpService は、起動で用意する MCP の中継 1 つと、その後ろの中継にマウントするトークンのフォルダ。
type mcpService struct {
	relay MCPRelay
	token sandbox.Mount
}

// mcpHashes は、MCP の中継のハッシュの一覧（組み合わせのハッシュに混ぜる）。
func mcpHashes(mcps []MCPRelay) []string {
	out := make([]string, len(mcps))
	for i, m := range mcps {
		out[i] = m.Hash()
	}
	return out
}

// mcpToken は、MCP の URL ごとのトークンのフォルダ（無ければ 0700 で作る）を後ろの中継にマウントする指定を返す。
// トークンがまだ無くてもマウントする（あとで moatly mcp login で置いたトークンが見える）。
// フォルダがシンボリックリンクなら止める。トークンの権限が広すぎれば止める。
func mcpToken(stateDir string, m MCPRelay) (sandbox.Mount, error) {
	dir := MCPTokenDir(stateDir, m.URL)
	login := "moatly mcp login " + m.Name + " --token"
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return sandbox.Mount{}, err
	}
	// mcp/ とその下のフォルダのどちらかがリンクなら、リンクの先をマウントしない
	for _, d := range []string{filepath.Dir(dir), dir} {
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return sandbox.Mount{}, err
		}
		if di, err := os.Lstat(d); err != nil || !di.IsDir() {
			return sandbox.Mount{}, fmt.Errorf("MCP token folder %s must be a folder, not a symbolic link (remove it, then run %s)", d, login)
		}
	}
	mount := sandbox.Mount{Source: dir, Target: MCPTokenTarget, ReadOnly: true}
	p := filepath.Join(dir, "token")
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return mount, nil
	}
	if err != nil {
		return sandbox.Mount{}, err
	}
	if !fi.Mode().IsRegular() {
		return sandbox.Mount{}, fmt.Errorf("MCP token %s must be a regular file (not a link or folder)\nnext: remove it, then run %s", p, login)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return sandbox.Mount{}, fmt.Errorf("MCP token %s can be read by other users\nnext: chmod 600 %s (or save it again: %s)", p, p, login)
	}
	return mount, nil
}

// mcpBackRequest は、MCP の後ろの中継の要求。どのネットワークで動くかは LLM の後ろの中継と同じ（relayBackRequest）。
func mcpBackRequest(m MCPRelay, rootless bool) runtime.ServiceRequest {
	return backRequest(MCPBackContainer(m.Hash()), MCPSocketVolume(m.Hash()), m.Env(), m.HostAccess, rootless)
}

// MCPTokenStatus は、トークンのファイル path の状態を、一覧に出す言い方で返す（中身は読まない。lstat だけ）。
// 使えない状態（権限が広い・ふつうのファイルでない・調べられない）なら ok は false。name は案内に出す MCP の名前。
func MCPTokenStatus(lstat func(string) (fs.FileInfo, error), path, name string) (status string, ok bool) {
	fi, err := lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "none", true
	case err != nil:
		return "unknown (" + err.Error() + ")", false
	case !fi.Mode().IsRegular():
		return "not a regular file (remove it, then run moatly mcp login " + name + " --token)", false
	case fi.Mode().Perm()&0o077 != 0:
		return fmt.Sprintf("token (mode %04o; run chmod 600 %s)", fi.Mode().Perm(), path), false
	}
	return "token", true
}

// MCPOAuthStore は、MCP の URL ごとの OAuth の置き場所。リフレッシュトークンなどの状態は <data>/mcp-oauth/<hash>/
// （どのコンテナにもマウントしない）、アクセストークンだけを中継が読む MCPTokenPath に書く。
func MCPOAuthStore(dataDir, url string) mcpauth.Store {
	return mcpauth.Store{Dir: filepath.Join(dataDir, "mcp-oauth", MCPHash(url)), TokenFile: MCPTokenPath(dataDir, url)}
}

// MCPAuthStatus は、MCP の URL の認証の状態を、一覧（moatly mcp list・doctor）に出す言い方で返す。
// サインインしていなければ MCPTokenStatus と同じ。サインイン済みなら oauth と、アクセストークンの期限の目安
// （リフレッシュトークンのある state.json は lstat だけ。期限は秘密を含まない status.json から読む）。使えない状態なら ok は false。
func MCPAuthStatus(lstat func(string) (fs.FileInfo, error), dataDir, url, name string, now time.Time) (status string, ok bool) {
	s := MCPOAuthStore(dataDir, url)
	p := s.StateFile()
	fi, err := lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return MCPTokenStatus(lstat, s.TokenFile, name)
	case err != nil:
		return "unknown (" + err.Error() + ")", false
	case !fi.Mode().IsRegular():
		return "oauth (" + p + " is not a regular file; remove it, then run moatly mcp login " + name + ")", false
	case fi.Mode().Perm()&0o077 != 0:
		return fmt.Sprintf("oauth (mode %04o; run chmod 600 %s)", fi.Mode().Perm(), p), false
	}
	if tok, good := MCPTokenStatus(lstat, s.TokenFile, name); !good {
		return tok, false
	}
	st, err := s.Status()
	if err != nil {
		return "oauth (cannot read the sign-in's status: " + err.Error() + "; run moatly mcp login " + name + ")", false
	}
	switch {
	case st.ExpiresAt.IsZero():
		return "oauth (signed in)", true
	case now.Before(st.ExpiresAt):
		return "oauth (access token expires in " + roughly(st.ExpiresAt.Sub(now)) + ")", true
	case st.Renewable:
		return "oauth (access token expired; moatly renews it at the next start)", true
	}
	return "oauth (sign-in expired; run moatly mcp login " + name + ")", false
}

// roughly は、長さ d の目安（1 分より長ければ分で切り捨て。例 2h5m・9m・40s）。
func roughly(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	h, m := int(d.Hours()), int(d.Minutes())%60
	if h == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh%dm", h, m)
}
