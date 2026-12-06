package mcpauth

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testStore(t *testing.T) Store {
	data := t.TempDir()
	return Store{Dir: filepath.Join(data, "mcp-oauth", "abc"), TokenFile: filepath.Join(data, "mcp", "abc", "token")}
}

func perm(t *testing.T, p string) fs.FileMode {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func Test状態は0700のフォルダに0600で保存し読み直せる(t *testing.T) {
	s := testStore(t)
	st := State{URL: "https://m/mcp", Resource: "https://m/mcp", TokenEndpoint: "https://as/token", Client: Client{ID: "cid"},
		RedirectURI: "http://127.0.0.1:5/callback", RefreshToken: "rt", IssuedAt: time.Unix(1000, 0).UTC(), ExpiresAt: time.Unix(1300, 0).UTC()}
	if err := s.Save(st); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got != st {
		t.Errorf("Load = %+v\nwant %+v", got, st)
	}
	if p := perm(t, s.Dir); p != 0o700 {
		t.Errorf("folder mode %o", p)
	}
	if p := perm(t, filepath.Dir(s.Dir)); p != 0o700 {
		t.Errorf("parent folder mode %o", p)
	}
	if p := perm(t, filepath.Join(s.Dir, "state.json")); p != 0o600 {
		t.Errorf("file mode %o", p)
	}
}

func Test状態が無ければErrNotExistを返す(t *testing.T) {
	if _, err := testStore(t).Load(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v", err)
	}
}

func Test状態のフォルダかファイルがシンボリックリンクなら書かない(t *testing.T) {
	s := testStore(t)
	other := t.TempDir()
	os.MkdirAll(filepath.Dir(s.Dir), 0o700)
	os.Symlink(other, s.Dir)
	if err := s.Save(State{RefreshToken: "rt"}); err == nil {
		t.Error("saved through a linked folder")
	}
	os.Remove(s.Dir)
	os.Mkdir(s.Dir, 0o700)
	os.Symlink(filepath.Join(other, "x"), filepath.Join(s.Dir, "state.json"))
	if err := s.Save(State{RefreshToken: "rt"}); err == nil {
		t.Error("saved over a link")
	}
	if _, err := os.Stat(filepath.Join(other, "x")); err == nil {
		t.Error("wrote to the link's target")
	}
}

func Testアクセストークンはその場で0600で書き直す(t *testing.T) {
	s := testStore(t)
	if err := s.WriteAccessToken("at-1-long-token"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Lstat(s.TokenFile)
	os.Chmod(s.TokenFile, 0o644)
	if err := s.WriteAccessToken("at-2"); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Lstat(s.TokenFile)
	if !os.SameFile(before, after) {
		t.Error("the token file was replaced, not rewritten in place")
	}
	if b, _ := os.ReadFile(s.TokenFile); string(b) != "at-2\n" {
		t.Errorf("token file = %q", b)
	}
	if p := perm(t, s.TokenFile); p != 0o600 {
		t.Errorf("file mode %o", p)
	}
	if p := perm(t, filepath.Dir(s.TokenFile)); p != 0o700 {
		t.Errorf("folder mode %o", p)
	}
}

func Testアクセストークンのファイルがシンボリックリンクなら書かない(t *testing.T) {
	s := testStore(t)
	target := filepath.Join(t.TempDir(), "x")
	os.MkdirAll(filepath.Dir(s.TokenFile), 0o700)
	os.Symlink(target, s.TokenFile)
	if err := s.WriteAccessToken("at"); err == nil {
		t.Error("wrote through a link")
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("wrote to the link's target")
	}
}

func Test保存すると期限だけの状態も書きリフレッシュトークンは含めない(t *testing.T) {
	s := testStore(t)
	st := State{RefreshToken: "rt-secret", IssuedAt: time.Unix(1000, 0).UTC(), ExpiresAt: time.Unix(1300, 0).UTC()}
	if err := s.Save(st); err != nil {
		t.Fatal(err)
	}
	got, err := s.Status()
	if err != nil {
		t.Fatal(err)
	}
	if got != (Status{IssuedAt: st.IssuedAt, ExpiresAt: st.ExpiresAt, Renewable: true}) {
		t.Errorf("Status = %+v", got)
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir, "status.json"))
	if len(b) == 0 || strings.Contains(string(b), "rt-secret") {
		t.Errorf("status.json = %q", b)
	}
}
