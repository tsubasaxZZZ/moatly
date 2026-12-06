package launch

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/tsubasaxZZZ/moatly/internal/agent"
	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// StateDirName は、エージェントの state のパス（コンテナの中）ごとの、ホスト側のフォルダの名前。
// 人が見て分かるよう最後の要素を先頭に付け、同じ名前の別のパスと混ざらないよう、パスから作った識別子を足す。
func StateDirName(p string) string {
	sum := sha256.Sum256([]byte(path.Clean(p)))
	return strings.TrimLeft(path.Base(p), ".") + "-" + hex.EncodeToString(sum[:])[:12]
}

// PrepareSession は、sessionDir の下に会話の履歴と設定を用意し、マウントの指定を返す。
func PrepareSession(sessionDir string, l agent.Launch) ([]sandbox.Mount, error) {
	var mounts []sandbox.Mount
	for _, p := range l.State {
		src, err := mkdirNoLinks(sessionDir, "state/"+StateDirName(p))
		if err != nil {
			return nil, err
		}
		mounts = append(mounts, sandbox.Mount{Source: src, Target: p})
	}
	if l.Config.Path != "" {
		dir, err := mkdirNoLinks(sessionDir, "config")
		if err != nil {
			return nil, err
		}
		src := filepath.Join(dir, StateDirName(l.Config.Path))
		if fi, err := os.Lstat(src); err == nil && !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is a symbolic link or not a regular file; moatly does not mount through links (remove it if you did not make it)", src)
		}
		if err := writeFile(src, l.Config.Content); err != nil {
			return nil, err
		}
		mounts = append(mounts, sandbox.Mount{Source: src, Target: l.Config.Path, ReadOnly: true})
	}
	return mounts, nil
}

// writeFile は設定を書く。中身は秘密を含まない（コンテナの中の利用者が読めるよう 0644）。
// 一時ファイルからの置き換え（rename）はしない: Mac の Podman machine の virtiofs が置き換える前の
// ファイルを見て、マウントに失敗することがあった。同じファイルのまま書き直す。
func writeFile(name string, data []byte) error {
	if old, err := os.ReadFile(name); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return os.WriteFile(name, data, 0o644)
}

// AgentEnv はエージェントのコンテナに渡す環境変数。
// プロキシの変数は moatly の値で、定義の env より優先する。relays は、プロキシを通さずに直接つなぐ中継（外の MCP の前の中継）の名前。
func AgentEnv(l agent.Launch, relays ...string) map[string]string {
	env := make(map[string]string, len(l.Env)+6)
	for k, v := range l.Env {
		env[k] = v
	}
	for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY", "https_proxy", "http_proxy"} {
		env[k] = ProxyURL
	}
	noProxy := NoProxy
	if len(relays) > 0 {
		noProxy = RelayName + "," + strings.Join(relays, ",") + ",localhost,127.0.0.1"
	}
	for _, k := range []string{"NO_PROXY", "no_proxy"} {
		env[k] = noProxy
	}
	return env
}

const (
	// ProxyURL は、柵の中から見た外への出口（moatly-proxy）。
	ProxyURL = "http://" + ProxyName + ":8888"
	// NoProxy は、プロキシを通さない宛先。LLM の中継には直接つなぐ。
	NoProxy = RelayName + ",localhost,127.0.0.1"
)

// ProfileStateMounts は、プロファイルの state（/home/agent からの相対パス）を、sessionDir の下の置き場所から書き込み可でマウントする指定を返す。
// 中身は同じ作業フォルダの次の起動にも残る。
func ProfileStateMounts(sessionDir string, state []string, l agent.Launch, agentName string) ([]sandbox.Mount, error) {
	var mounts []sandbox.Mount
	for _, p := range state {
		target := agent.AgentHome + "/" + p
		if l.Config.Path != "" && overlaps(target, path.Dir(l.Config.Path)) {
			// 設定のフォルダに書けると、エージェントの設定を足せてしまう
			return nil, fmt.Errorf("profile state %q overlaps the config folder %s of agent %q; choose another path", p, path.Dir(l.Config.Path), agentName)
		}
		for _, st := range l.State {
			if overlaps(target, st) {
				// 同じ場所を 2 つの置き場所からマウントすると、どちらに書かれるかがあいまいになる
				return nil, fmt.Errorf("profile state %q overlaps the state folder %s of agent %q; choose another path", p, st, agentName)
			}
		}
		src, err := mkdirNoLinks(sessionDir, "profile-state/"+p)
		if err != nil {
			return nil, err
		}
		mounts = append(mounts, sandbox.Mount{Source: src, Target: target})
	}
	return mounts, nil
}

// overlaps は、a と b が同じパスか、一方がもう一方の下にあるか。
func overlaps(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// mkdirNoLinks は、base の下に rel のフォルダを 0700 で作る。base より下の要素は 1 つずつ Lstat で確かめ、
// シンボリックリンクやフォルダでないものがあれば止める（MkdirAll はリンクをたどり、リンクの先に作ってしまう）。
// base より下は、前の起動のエージェントが書けた場所かもしれない。リンクを残されると、次の起動でホストの別の場所がマウントの元になる。
func mkdirNoLinks(base, rel string) (string, error) {
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", err
	}
	p := base
	for _, e := range strings.Split(filepath.ToSlash(rel), "/") {
		p = filepath.Join(p, e)
		fi, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			if err := os.Mkdir(p, 0o700); err != nil {
				return "", err
			}
			continue
		}
		if err != nil {
			return "", err
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			return "", fmt.Errorf("%s is a symbolic link; moatly does not mount through links (remove it if you did not make it)", p)
		}
		if !fi.IsDir() {
			return "", fmt.Errorf("%s is not a folder", p)
		}
	}
	return p, nil
}
