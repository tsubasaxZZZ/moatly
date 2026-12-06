package mcpauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Store は、MCP の URL 1 つのトークンの置き場所。
type Store struct {
	Dir       string // <data>/mcp-oauth/<hash>: リフレッシュトークンなど。どのコンテナにもマウントしない
	TokenFile string // <data>/mcp/<hash>/token: アクセストークンだけ。後ろの中継が読む
}

// State は、サインインのあとに保存するもの（state.json）。
type State struct {
	URL           string    `json:"url"`
	Resource      string    `json:"resource"`
	Issuer        string    `json:"issuer"`
	TokenEndpoint string    `json:"token_endpoint"`
	Client        Client    `json:"client"`
	RedirectURI   string    `json:"redirect_uri"`
	Scope         string    `json:"scope,omitempty"`
	RefreshToken  string    `json:"refresh_token,omitempty"`
	IssuedAt      time.Time `json:"issued_at"`           // アクセストークンを受け取った時刻
	ExpiresAt     time.Time `json:"expires_at,omitzero"` // アクセストークンの期限（知らされなければ空）
}

// StateFile は、状態のファイルの場所。
func (s Store) StateFile() string { return filepath.Join(s.Dir, "state.json") }

// Save は、状態を 0600 で保存する（フォルダは 0700）。一覧のための、秘密を含まない status.json も書く。
// 一時のファイルに書いてから置き換える（このフォルダはどのコンテナにもマウントしないので、置き換えても見え方の問題は無い）。
func (s Store) Save(st State) error {
	if err := privateDirs(s.Dir); err != nil {
		return err
	}
	if err := writeJSON(s.Dir, s.StateFile(), st); err != nil {
		return err
	}
	return writeJSON(s.Dir, s.statusFile(), Status{IssuedAt: st.IssuedAt, ExpiresAt: st.ExpiresAt, Renewable: st.RefreshToken != ""})
}

func (s Store) statusFile() string { return filepath.Join(s.Dir, "status.json") }

// Status は、秘密を含まない状態を読む（無ければ fs.ErrNotExist）。
func (s Store) Status() (Status, error) {
	var st Status
	b, err := os.ReadFile(s.statusFile())
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("%s: %w", s.statusFile(), err)
	}
	return st, nil
}

// writeJSON は、v を JSON で p に 0600 で書く（dir の一時のファイルから置き換える）。p がふつうのファイルでなければ書かない。
func writeJSON(dir, p string, v any) error {
	if fi, err := os.Lstat(p); err == nil && !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file; nothing was saved (remove it, then sign in again)", p)
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".state-*") // 0600 で作られる
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // 置き換えたあとは無い
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Load は、保存した状態を読む（無ければ fs.ErrNotExist）。
func (s Store) Load() (State, error) {
	var st State
	b, err := os.ReadFile(s.StateFile())
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("%s: %w", s.StateFile(), err)
	}
	return st, nil
}

// WriteAccessToken は、アクセストークンを中継が読むファイルに 0600 で書く。
// 置き換え（rename）ではなく、同じファイルのまま書き直す: macOS の Podman machine では、置き換えたファイルが
// VM の中で数秒見えなくなり、そのあいだ中継がトークンなしで送ってしまう。書き直しなら、見えるのが古いトークンで済む
// （期限の半分で更新するので、古いトークンもまだ効く）。
func (s Store) WriteAccessToken(tok string) error {
	if err := privateDirs(filepath.Dir(s.TokenFile)); err != nil {
		return err
	}
	f, err := os.OpenFile(s.TokenFile, os.O_WRONLY|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return fmt.Errorf("cannot write the access token to %s (it must be a regular file, not a link): %w", s.TokenFile, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file; nothing was written", s.TokenFile)
	}
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	// 先に書いてから切り詰める（読む側が空のファイルを見るあいだを作らない）
	b := []byte(tok + "\n")
	if _, err := f.WriteAt(b, 0); err != nil {
		return err
	}
	if err := f.Truncate(int64(len(b))); err != nil {
		return err
	}
	return f.Close()
}

// privateDirs は、dir とその親（<data>/mcp-oauth・<data>/mcp）を 0700 で作り、どちらもリンクでないことを確かめる。
func privateDirs(dir string) error {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(filepath.Dir(parent), 0o700); err != nil {
		return err
	}
	for _, d := range []string{parent, dir} {
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		fi, err := os.Lstat(d)
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return fmt.Errorf("%s must be a folder, not a symbolic link; nothing was saved (remove it, then sign in again)", d)
		}
		if err := os.Chmod(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// Status は、一覧（moatly mcp list・doctor）に出すための、秘密を含まない状態（status.json）。
type Status struct {
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at,omitzero"`
	Renewable bool      `json:"renewable"` // リフレッシュトークンがある
}
