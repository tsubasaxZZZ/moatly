package config

// テストリスト（moatly mcp add・remove が、設定ファイルかプロファイルの mcp: を書き換える）
//   [x] ファイルが無ければ 0600 で作り、mcp: <名前>: {url: ...} を書く
//   [x] ほかの項目とコメントは残す。既にあるファイルの権限はそのまま
//   [x] 同じ名前がもうあればエラー（何も書かない）
//   [x] 名前・URL が正しくなければエラー（何も書かない）
//   [x] 書いた結果が設定ファイル（またはプロファイル）として読めなければエラー（何も書かない）
//   [x] ファイルがシンボリックリンクなら書かない
//   [x] remove: 名前を消す。最後の 1 つなら mcp: ごと消す。無ければ見つからないと返す
//   [x] MCPIn: ファイルの mcp: を読む（無ければ空）

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddMCP_ファイルが無ければ0600で作る(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := AddMCP(p, SettingsFile, "docs", "https://mcp.example/mcp"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v, %v", fi, err)
	}
	cfg, err := Load(p)
	if err != nil || cfg.MCP["docs"].URL != "https://mcp.example/mcp" {
		t.Errorf("%+v, %v", cfg.MCP, err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAddMCP_ほかの項目とコメントと権限は残す(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	orig := "# my settings\nworkdir: rw # keep this\nprofiles: [docs]\nmcp:\n  first:\n    url: https://a.example/mcp\n"
	if err := os.WriteFile(p, []byte(orig), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := AddMCP(p, SettingsFile, "second", "https://b.example/mcp"); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	for _, want := range []string{"# my settings", "# keep this", "workdir: rw", "first:", "second:", "url: https://b.example/mcp"} {
		if !strings.Contains(got, want) {
			t.Errorf("file = %q, want %q", got, want)
		}
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v", fi.Mode())
	}
}

func TestAddMCP_同じ名前や正しくない名前とURLや読めなくなる結果はエラーで何も書かない(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	orig := "mcp:\n  docs:\n    url: https://a.example/mcp\n"
	if err := os.WriteFile(p, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{"docs", "https://b.example/mcp"}, {"Bad", "https://b.example/mcp"}, {"ok", "http://b.example/mcp"}, {"developer", "https://b.example/mcp"}} {
		if err := AddMCP(p, SettingsFile, c[0], c[1]); err == nil {
			t.Errorf("%v: no error", c)
		}
	}
	// 設定ファイルとして読めない（知らない項目がある）ファイルには書かない
	bad := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(bad, []byte("unknown: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AddMCP(bad, SettingsFile, "docs", "https://b.example/mcp"); err == nil {
		t.Error("bad: no error")
	}
	if got := readFile(t, p); got != orig {
		t.Errorf("file changed: %q", got)
	}
	if got := readFile(t, bad); got != "unknown: 1\n" {
		t.Errorf("bad changed: %q", got)
	}
}

func TestAddMCP_プロファイルとして確かめる(t *testing.T) {
	p := filepath.Join(t.TempDir(), "work.yaml")
	if err := os.WriteFile(p, []byte("egress: [docs.example.com:443]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AddMCP(p, ProfileFile, "tickets", "https://t.example/mcp"); err != nil {
		t.Fatal(err)
	}
	pr, ok, err := ProfileDir{Dir: filepath.Dir(p)}.Profile("work")
	if err != nil || !ok || pr.MCP["tickets"].URL != "https://t.example/mcp" || len(pr.Egress) != 1 {
		t.Errorf("%+v, %v", pr, err)
	}
}

func TestAddMCP_シンボリックリンクには書かない(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.yaml")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "config.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := AddMCP(link, SettingsFile, "docs", "https://a.example/mcp"); err == nil {
		t.Error("no error")
	}
}

func TestRemoveMCP_名前を消し最後の1つならmcpごと消し無ければ見つからない(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte("workdir: rw\nmcp:\n  a:\n    url: https://a.example/mcp\n  b:\n    url: https://b.example/mcp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RemoveMCP(p, SettingsFile, "a"); err != nil {
		t.Fatal(err)
	}
	if m, _ := MCPIn(p); len(m) != 1 || m["b"].URL != "https://b.example/mcp" {
		t.Errorf("after a: %v", m)
	}
	if err := RemoveMCP(p, SettingsFile, "b"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, p); strings.Contains(got, "mcp") || !strings.Contains(got, "workdir: rw") {
		t.Errorf("file = %q", got)
	}
	if err := RemoveMCP(p, SettingsFile, "b"); !errors.Is(err, ErrMCPNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestMCPIn_ファイルが無ければ空(t *testing.T) {
	m, err := MCPIn(filepath.Join(t.TempDir(), "none.yaml"))
	if err != nil || len(m) != 0 {
		t.Errorf("%v, %v", m, err)
	}
}
