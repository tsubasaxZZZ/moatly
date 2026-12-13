package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/mcpauth"
	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// MCPHash は、MCP の URL（設定に書いたまま）の SHA-256 の先頭 12 桁の 16 進。
// トークンのフォルダと OAuth の置き場所の名前に使う（URL ごとに分ける）。中継の名前は ServiceHash で決める。
func MCPHash(url string) string {
	sum := sha256.Sum256([]byte(url))
	return hex.EncodeToString(sum[:])[:12]
}

// MCPTokenDir は、MCP の URL ごとのトークンのフォルダ（dataDir は DataDir）。後ろの中継には、このフォルダだけをマウントする。
func MCPTokenDir(dataDir, url string) string { return filepath.Join(dataDir, "mcp", MCPHash(url)) }

// MCPTokenPath は、MCP の URL ごとのトークンのファイル。moatly mcp login <名前> --token が書く（OAuth では moatly が書き換える）。
func MCPTokenPath(dataDir, url string) string {
	return filepath.Join(MCPTokenDir(dataDir, url), "token")
}

// MCPTokenTarget は、MCP の後ろの中継のコンテナの中で、トークンのフォルダ（MCPTokenDir）をマウントする場所。
// トークンは MCPTokenTarget/token（containers/llm/service.go の規則 mcp の secretFile。要求のたびに読む）。
const MCPTokenTarget = "/run/secrets/mcp"

// mcpToken は、MCP の URL ごとのトークンのフォルダ（無ければ 0700 で作る）を後ろの中継にマウントする指定を返す。
// トークンがまだ無くてもマウントする（あとで moatly mcp login で置いたトークンが見える）。
// フォルダ（mcp/ とその下）がシンボリックリンクなら止める。トークンの権限が広すぎれば止める。
func mcpToken(stateDir string, m ServiceRelay) (sandbox.Mount, error) {
	dir := MCPTokenDir(stateDir, m.URL)
	login := "moatly mcp login " + m.Name + " --token"
	return secretMount([]string{filepath.Dir(dir), dir}, filepath.Join(dir, "token"), MCPTokenTarget, secretWords{
		folder: func(d string) string {
			return fmt.Sprintf("MCP token folder %s must be a folder, not a symbolic link (remove it, then run %s)", d, login)
		},
		regular: func(p string) string {
			return fmt.Sprintf("MCP token %s must be a regular file (not a link or folder)\nnext: remove it, then run %s", p, login)
		},
		open: func(p string) string {
			return fmt.Sprintf("MCP token %s can be read by other users\nnext: chmod 600 %s (or save it again: %s)", p, p, login)
		},
	})
}

// MCPTokenStatus は、トークンのファイル path の状態を、一覧に出す言い方で返す（中身は読まない。lstat だけ）。
// 使えない状態（権限が広い・ふつうのファイルでない・調べられない）なら ok は false。name は案内に出す MCP の名前。
func MCPTokenStatus(lstat func(string) (fs.FileInfo, error), path, name string) (status string, ok bool) {
	return secretStatus(lstat, path, "token", "moatly mcp login "+name+" --token")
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
