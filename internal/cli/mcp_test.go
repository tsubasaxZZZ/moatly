package cli

// テストリスト（moatly mcp add・list・login・remove）
//   [x] add: 端末でなければ断る（error: の 2 行。何も書かない）
//   [x] add: 設定ファイルの mcp: に書き、次にやること（トークンが要るなら moatly mcp login <名前> --token）を言う
//   [x] add -p: プロファイルのファイルの mcp: に書く（無ければ作る）。-p で有効にしたときに使うと言う
//   [x] add: 名前・URL が正しくなければエラー（何も書かない）
//   [x] add: 同じ名前がほかの場所（設定ファイル・ほかのプロファイル）にあれば断る
//   [x] add: プロファイルの名前が正しくなければエラー
//   [x] list: 名前・URL・書いてある場所・トークンの有無を出す。無ければ add の案内
//   → login: --token が無いときは OAuth のサインイン（W42。mcpoauth_test.go）
//   [x] login --token: 端末でなければ断る
//   [x] login --token: 隠した入力でトークンを読み、<data>/mcp/<URL のハッシュ>/token に 0600 で書く（フォルダは 0700）
//   [x] login --token: 知らない名前ならエラー（moatly mcp list の案内）
//   [x] login --token: 既にあれば [y/N] で確かめる。y でなければ今のトークンを残す
//   [x] login --token: 空なら保存しない
//   [x] login --token: mcp/ やトークンのフォルダがシンボリックリンクなら書かずに止める
//   [x] login: 同じ名前が別の URL で 2 か所にあれば、-p で選ぶよう言う
//   [x] remove: 設定から消し、保存したトークンも消す
//   [x] remove: ほかの場所に同じ URL があれば、トークンは残す
//   [x] remove: 知らない名前ならエラー
//   [x] remove: 2 か所にあれば -p で選ぶよう言う。-p ならそのプロファイルから消す

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

// settingsFile は、一時のホームの設定ファイル。
func settingsFile(h SecretHost) string {
	return filepath.Join(h.Home, ".config", "moatly", "config.yaml")
}

func TestMCPAdd_端末でなければ断り何も書かない(t *testing.T) {
	h, out := loginHost(t, &fakeTerminal{tty: false})
	err := MCPAdd(h, "docs", "https://mcp.example/mcp", "")
	if !errors.Is(err, ErrReported) {
		t.Fatalf("err = %v", err)
	}
	if !strings.HasPrefix(out.String(), "error: moatly mcp add must be run by a person in a terminal\n") {
		t.Errorf("out = %q", out)
	}
	if _, err := os.Stat(settingsFile(h)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("settings file was written: %v", err)
	}
}

// tty は、人が打ち込む端末の偽物。
func tty(lines ...string) *fakeTerminal { return &fakeTerminal{tty: true, lines: lines} }

func TestMCPAdd_設定ファイルのmcpに書き次にやることを言う(t *testing.T) {
	h, out := loginHost(t, tty())
	if err := MCPAdd(h, "docs", "https://mcp.example/mcp", ""); err != nil {
		t.Fatal(err)
	}
	m, err := config.MCPIn(settingsFile(h))
	if err != nil || m["docs"].URL != "https://mcp.example/mcp" {
		t.Errorf("%v, %v", m, err)
	}
	want := "Added the MCP server docs (https://mcp.example/mcp) to ~/.config/moatly/config.yaml.\n" +
		"The agent reaches it through moatly's relay, in every run. What the agent sends to it leaves this machine.\n" +
		"If it needs a token, save it with: moatly mcp login docs --token\n"
	if out.String() != want {
		t.Errorf("out = %q\nwant %q", out, want)
	}
}

// profileFile は、一時のホームのプロファイルのファイル。
func profileFile(h SecretHost, name string) string {
	return filepath.Join(h.Home, ".config", "moatly", "profiles", name+".yaml")
}

func TestMCPAdd_pならプロファイルのmcpに書く(t *testing.T) {
	h, out := loginHost(t, tty())
	if err := MCPAdd(h, "local", "http://localhost:11997/mcp", "work"); err != nil {
		t.Fatal(err)
	}
	m, err := config.MCPIn(profileFile(h, "work"))
	if err != nil || m["local"].URL != "http://localhost:11997/mcp" {
		t.Errorf("%v, %v", m, err)
	}
	want := "Added the MCP server local (http://localhost:11997/mcp) to the profile work (~/.config/moatly/profiles/work.yaml).\n" +
		"The agent reaches it through moatly's relay, when the profile is enabled (moatly -p work).\n" +
		"If it needs a token, save it with: moatly mcp login local --token\n"
	if out.String() != want {
		t.Errorf("out = %q\nwant %q", out, want)
	}
}

func TestMCPAdd_正しくない名前やURLやプロファイルの名前はエラーで何も書かない(t *testing.T) {
	h, _ := loginHost(t, tty())
	for _, c := range [][3]string{{"Bad", "https://a.example/mcp", ""}, {"ok", "http://a.example/mcp", ""}, {"ok", "https://a.example/mcp", "../x"}, {"ok", "https://a.example/mcp", "A"}} {
		if err := MCPAdd(h, c[0], c[1], c[2]); err == nil {
			t.Errorf("%v: no error", c)
		}
	}
	if _, err := os.Stat(filepath.Join(h.Home, ".config")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something was written: %v", err)
	}
}

func TestMCPAdd_同じ名前がほかの場所にあれば断る(t *testing.T) {
	h, _ := loginHost(t, tty())
	if err := MCPAdd(h, "docs", "https://a.example/mcp", "work"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"", "other"} {
		err := MCPAdd(h, "docs", "https://b.example/mcp", p)
		if err == nil || !strings.Contains(err.Error(), `profile "work"`) {
			t.Errorf("-p %q: err = %v", p, err)
		}
	}
	if m, _ := config.MCPIn(settingsFile(h)); len(m) != 0 {
		t.Errorf("settings = %v", m)
	}
}

// writeToken は、url のトークンのファイルを mode で置く（moatly mcp login と同じ場所）。
func writeToken(t *testing.T, h SecretHost, url, token string, mode os.FileMode) string {
	t.Helper()
	p := launch.MCPTokenPath(launch.DataDir(h.Getenv, h.Home), url)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(token), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMCPList_名前とURLと場所とトークンの有無を出す(t *testing.T) {
	h, out := loginHost(t, tty())
	for _, c := range [][3]string{{"docs", "https://mcp.example/mcp", ""}, {"local", "http://localhost:11997/mcp", "work"}, {"wide", "https://w.example/mcp", ""}} {
		if err := MCPAdd(h, c[0], c[1], c[2]); err != nil {
			t.Fatal(err)
		}
	}
	writeToken(t, h, "https://mcp.example/mcp", "secret-token", 0o600)
	p := writeToken(t, h, "https://w.example/mcp", "t", 0o644)
	out.Reset()
	if err := MCPList(h); err != nil {
		t.Fatal(err)
	}
	want := "NAME    URL                          WHERE                                     AUTH\n" +
		"docs    https://mcp.example/mcp      settings (~/.config/moatly/config.yaml)   token\n" +
		"wide    https://w.example/mcp        settings (~/.config/moatly/config.yaml)   token (mode 0644; run chmod 600 " + p + ")\n" +
		"local   http://localhost:11997/mcp   profile work (moatly -p work)             none\n"
	if out.String() != want {
		t.Errorf("out =\n%s\nwant\n%s", out, want)
	}
	if strings.Contains(out.String(), "secret-token") {
		t.Error("トークンの中身が出た")
	}
}

func TestMCPList_無ければaddの案内(t *testing.T) {
	h, out := loginHost(t, tty())
	if err := MCPList(h); err != nil {
		t.Fatal(err)
	}
	if out.String() != "No MCP servers. Add one with: moatly mcp add <name> <url>\n" {
		t.Errorf("out = %q", out)
	}
}

func TestMCPLogin_端末でなければ断る(t *testing.T) {
	term := &fakeTerminal{tty: false, hidden: "tok"}
	h, out := loginHost(t, term)
	if err := MCPLogin(h, "docs", true, ""); !errors.Is(err, ErrReported) {
		t.Fatalf("err = %v", err)
	}
	if !strings.HasPrefix(out.String(), "error: moatly mcp login must be run by a person in a terminal\n") || term.readHidden {
		t.Errorf("out = %q, readHidden = %v", out, term.readHidden)
	}
}

func TestMCPLogin_隠した入力でトークンを読みURLごとの場所に0600で書く(t *testing.T) {
	term := tty()
	h, out := loginHost(t, term)
	if err := MCPAdd(h, "docs", "https://mcp.example/mcp", ""); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	term.hidden = "  tok-123\n"
	if err := MCPLogin(h, "docs", true, ""); err != nil {
		t.Fatal(err)
	}
	p := launch.MCPTokenPath(launch.DataDir(h.Getenv, h.Home), "https://mcp.example/mcp")
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "tok-123" {
		t.Fatalf("token = %q, %v", b, err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode())
	}
	if fi, _ := os.Stat(filepath.Dir(p)); fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v", fi.Mode())
	}
	want := "Token for the MCP server docs at https://mcp.example/mcp\n(input is hidden; press Enter when done): \n" +
		"Saved to " + short(h.Home, p) + " (mode 0600).\nOnly the relay for docs reads it. The agent never sees the token.\n"
	if out.String() != want {
		t.Errorf("out = %q\nwant %q", out, want)
	}
}

func TestMCPLogin_知らない名前や空のトークンやリンクのフォルダなら保存しない(t *testing.T) {
	term := tty()
	h, _ := loginHost(t, term)
	if err := MCPLogin(h, "nope", true, ""); err == nil || !strings.Contains(err.Error(), "moatly mcp list") {
		t.Errorf("unknown: err = %v", err)
	}
	if err := MCPAdd(h, "docs", "https://mcp.example/mcp", ""); err != nil {
		t.Fatal(err)
	}
	term.hidden = "  \n"
	if err := MCPLogin(h, "docs", true, ""); err == nil {
		t.Error("empty: no error")
	}
	data := launch.DataDir(h.Getenv, h.Home)
	p := launch.MCPTokenPath(data, "https://mcp.example/mcp")
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("empty: saved %v", err)
	}
	// mcp/ がリンクなら、リンクの先に書かない
	elsewhere := t.TempDir()
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(data, "mcp")); err != nil {
		t.Fatal(err)
	}
	term.hidden = "tok"
	if err := MCPLogin(h, "docs", true, ""); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("link: err = %v", err)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Errorf("link: wrote %v", entries)
	}
}

func TestMCPLogin_既にあればyNで確かめyでなければ残す(t *testing.T) {
	term := tty()
	h, out := loginHost(t, term)
	if err := MCPAdd(h, "docs", "https://mcp.example/mcp", ""); err != nil {
		t.Fatal(err)
	}
	p := writeToken(t, h, "https://mcp.example/mcp", "old", 0o600)
	term.lines, term.hidden = []string{"n\n"}, "new"
	out.Reset()
	if err := MCPLogin(h, "docs", true, ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "old" || term.readHidden || !strings.Contains(out.String(), "Kept the saved token.") {
		t.Errorf("n: token %q, out %q", b, out)
	}
	term.lines = []string{"y\n"}
	if err := MCPLogin(h, "docs", true, ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Errorf("y: token %q", b)
	}
}

func TestMCPLogin_同じ名前が2か所にあればpで選ぶよう言う(t *testing.T) {
	h, _ := loginHost(t, tty("y\n"))
	// moatly mcp add は重ねて書かないので、人が手で書いたもの
	for _, f := range []string{settingsFile(h), profileFile(h, "work")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("mcp:\n  docs:\n    url: https://"+filepath.Base(f)+".example/mcp\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	err := MCPLogin(h, "docs", true, "")
	if err == nil || !strings.Contains(err.Error(), "-p") {
		t.Errorf("err = %v", err)
	}
	h.In.(*fakeTerminal).hidden = "tok"
	if err := MCPLogin(h, "docs", true, "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(launch.MCPTokenPath(launch.DataDir(h.Getenv, h.Home), "https://work.yaml.example/mcp")); err != nil {
		t.Errorf("-p work: %v", err)
	}
}

func TestMCPRemove_設定から消し保存したトークンも消す(t *testing.T) {
	h, out := loginHost(t, tty())
	if err := MCPAdd(h, "docs", "https://mcp.example/mcp", ""); err != nil {
		t.Fatal(err)
	}
	p := writeToken(t, h, "https://mcp.example/mcp", "tok", 0o600)
	out.Reset()
	if err := MCPRemove(h, "docs", ""); err != nil {
		t.Fatal(err)
	}
	if m, _ := config.MCPIn(settingsFile(h)); len(m) != 0 {
		t.Errorf("settings = %v", m)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("token remains: %v", err)
	}
	want := "Removed the MCP server docs from ~/.config/moatly/config.yaml.\nRemoved its saved token.\n"
	if out.String() != want {
		t.Errorf("out = %q\nwant %q", out, want)
	}
	if err := MCPRemove(h, "docs", ""); err == nil || !strings.Contains(err.Error(), "moatly mcp list") {
		t.Errorf("again: err = %v", err)
	}
}

func TestMCPRemove_ほかの場所に同じURLがあればトークンは残す(t *testing.T) {
	h, out := loginHost(t, tty())
	if err := MCPAdd(h, "docs", "https://mcp.example/mcp", ""); err != nil {
		t.Fatal(err)
	}
	if err := MCPAdd(h, "docs2", "https://mcp.example/mcp", "work"); err != nil {
		t.Fatal(err)
	}
	p := writeToken(t, h, "https://mcp.example/mcp", "tok", 0o600)
	out.Reset()
	if err := MCPRemove(h, "docs2", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Errorf("token removed: %v", err)
	}
	if !strings.Contains(out.String(), "Kept its saved token: docs also uses https://mcp.example/mcp.") {
		t.Errorf("out = %q", out)
	}
}

// runMCPCmd は、moatly mcp ... の引数を解釈し、呼ばれたものを記録する。
func runMCPCmd(t *testing.T, args ...string) ([]string, error) {
	t.Helper()
	var got []string
	cmd := NewCommand(func(o launch.Options) error {
		t.Fatalf("起動が呼ばれた: %q", args)
		return nil
	}, func(bool) error { return nil })
	AddMCP(cmd, MCPCommands{
		Add: func(name, url, profile string) error {
			got = append(got, "add", name, url, profile)
			return nil
		},
		List: func() error { got = append(got, "list"); return nil },
		Login: func(name string, token bool, profile string) error {
			got = append(got, "login", name, strconv.FormatBool(token), profile)
			return nil
		},
		Remove: func(name, profile string) error {
			got = append(got, "remove", name, profile)
			return nil
		},
	})
	cmd.SetOut(&strings.Builder{})
	cmd.SetErr(&strings.Builder{})
	cmd.SetArgs(args)
	return got, cmd.Execute()
}

func TestAddMCP_moatly_mcpのサブコマンドの引数(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"mcp", "add", "docs", "https://mcp.example/mcp"}, "add docs https://mcp.example/mcp "},
		{[]string{"mcp", "add", "docs", "https://mcp.example/mcp", "-p", "work"}, "add docs https://mcp.example/mcp work"},
		{[]string{"mcp", "list"}, "list"},
		{[]string{"mcp", "login", "docs", "--token"}, "login docs true "},
		{[]string{"mcp", "login", "docs"}, "login docs false "},
		{[]string{"mcp", "login", "docs", "--token", "-p", "work"}, "login docs true work"},
		{[]string{"mcp", "remove", "docs"}, "remove docs "},
		{[]string{"mcp", "remove", "docs", "-p", "work"}, "remove docs work"},
	} {
		got, err := runMCPCmd(t, c.args...)
		if err != nil || strings.Join(got, " ") != c.want {
			t.Errorf("%q: got %q, %v, want %q", c.args, strings.Join(got, " "), err, c.want)
		}
	}
	for _, bad := range [][]string{{"mcp", "add", "docs"}, {"mcp", "login"}, {"mcp", "remove"}, {"mcp", "list", "x"}} {
		if got, err := runMCPCmd(t, bad...); err == nil || len(got) != 0 {
			t.Errorf("%q: got %q, err = %v", bad, got, err)
		}
	}
}
