package cli

// テストリスト（moatly login llm / moatly logout llm。API キーだけを扱う）
//   [x] 標準入力が端末でなければ断る（error: ... の 2 行を Err に。キーを読まない・何も書かない）
//   [x] login のあとの名前は llm と otel だけ。ほかは unknown secret
//   [x] 隠した入力でキーを読み、<置き場所>/llm/key に 0600 で書く（フォルダは 0700）。案内の文はユーザーが見た形
//   [x] 案内の 1 行目に、効いている llm.url を出す
//   [x] 前後の空白・改行を取り除いて書く
//   [x] 空なら保存しない
//   [x] 既にあれば Replace it? [y/N] で確かめる。y でなければ今のキーを残す
//   [x] y/N の問いで Ctrl-D（EOF）なら、N と同じに今のキーを残す
//   [x] キーの入力で Ctrl-D（EOF）なら、空と同じに保存しない
//   [x] キーの場所やフォルダがシンボリックリンクなら、書かずに止める
//   [x] キーの場所がふつうのファイルでない（フォルダなど）なら、書かずに止める
//   [x] 既にあるフォルダの権限が広ければ 0700 に狭める
//   - キーの中身はどこにも出さない（出力・エラー）: 出力を丸ごと比べるテストで確かめている。エラーの文にもキーを入れていない
//   - 入力を読めなければエラー（保存の段で一緒に書いてしまい、最初から通るのでテストは書かない）
//   [x] logout llm はキーのファイルを消す。なければそう言う
//   [x] moatly login llm・moatly logout llm はサブコマンドが先に取る。名前がなければエラー

import (
	"errors"
	"github.com/tsubasaxZZZ/moatly/internal/launch"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeTerminal は、人の入力の偽物。
type fakeTerminal struct {
	tty        bool
	hidden     string // ReadHidden が返すもの
	hiddenErr  error
	lines      []string // ReadLine が順に返すもの
	readHidden bool     // ReadHidden が呼ばれた
}

func (f *fakeTerminal) IsTerminal() bool { return f.tty }

func (f *fakeTerminal) ReadHidden() ([]byte, error) {
	f.readHidden = true
	return []byte(f.hidden), f.hiddenErr
}

func (f *fakeTerminal) ReadLine() (string, error) {
	if len(f.lines) == 0 {
		return "", io.EOF
	}
	l := f.lines[0]
	f.lines = f.lines[1:]
	return l, nil
}

// loginHost は、一時のホームと偽の端末を使う。
func loginHost(t *testing.T, term *fakeTerminal) (SecretHost, *strings.Builder) {
	t.Helper()
	var out strings.Builder
	return SecretHost{
		Getenv: func(string) string { return "" },
		Home:   t.TempDir(),
		In:     term,
		Out:    &out,
		Err:    &out,
	}, &out
}

// keyFile は、一時のホームのキーの場所。
func keyFile(h SecretHost) string {
	return filepath.Join(h.Home, ".local", "share", "moatly", "llm", "key")
}

func TestLogin_端末でなければ断る(t *testing.T) {
	term := &fakeTerminal{tty: false, hidden: "sk-dummy-pipe"}
	h, out := loginHost(t, term)
	err := Login(h, "llm")
	if !errors.Is(err, ErrReported) {
		t.Fatalf("err = %v, want ErrReported", err)
	}
	const want = "error: moatly login must be run by a person in a terminal\n(an API key should not pass through scripts or AI agents)\n"
	if out.String() != want {
		t.Errorf("出力 = %q, want %q", out.String(), want)
	}
	if term.readHidden {
		t.Error("端末でないのにキーを読んだ")
	}
	if _, err := os.Lstat(keyFile(h)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("キーのファイルができた: %v", err)
	}
}

func TestLogin_名前はllmとotelだけでほかはunknownsecret(t *testing.T) {
	term := &fakeTerminal{tty: true, hidden: "sk-dummy-kb"}
	h, _ := loginHost(t, term)
	err := Login(h, "kb")
	if err == nil || err.Error() != `unknown secret "kb" (available: llm, otel)` {
		t.Errorf("err = %v", err)
	}
	if term.readHidden {
		t.Error("知らない名前なのにキーを読んだ")
	}
}

// perm は、p の権限。
func perm(t *testing.T, p string) os.FileMode {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func TestLogin_隠した入力でキーを読み0600で書く(t *testing.T) {
	term := &fakeTerminal{tty: true, hidden: "sk-dummy-save"}
	h, out := loginHost(t, term)
	if err := Login(h, "llm"); err != nil {
		t.Fatal(err)
	}
	p := keyFile(h)
	got, err := os.ReadFile(p)
	if err != nil || string(got) != "sk-dummy-save" {
		t.Errorf("キーのファイルの中身が違う（%d バイト。中身は出さない）: %v", len(got), err)
	}
	if m := perm(t, p); m != 0o600 {
		t.Errorf("ファイルの権限 = %04o, want 0600", m)
	}
	if m := perm(t, filepath.Dir(p)); m != 0o700 {
		t.Errorf("フォルダの権限 = %04o, want 0700", m)
	}
	want := "API key for the LLM at http://localhost:11434/v1\n" +
		"(input is hidden; press Enter when done): \n" +
		"Saved to ~/.local/share/moatly/llm/key (mode 0600).\n" +
		"Only the LLM relay reads it. The agent never sees the key.\n"
	if out.String() != want {
		t.Errorf("出力 =\n%q\nwant\n%q", out.String(), want)
	}
}

func TestLogin_案内の1行目に効いているllmurlを出す(t *testing.T) {
	h, out := loginHost(t, &fakeTerminal{tty: true, hidden: "sk-dummy-url"})
	cfg := filepath.Join(h.Home, ".config", "moatly", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("llm:\n  url: https://llm.example.com/v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Login(h, "llm"); err != nil {
		t.Fatal(err)
	}
	if first := strings.SplitN(out.String(), "\n", 2)[0]; first != "API key for the LLM at https://llm.example.com/v1" {
		t.Errorf("1 行目 = %q", first)
	}
}

func TestLogin_設定を読めなければ宛先なしで案内する(t *testing.T) {
	h, out := loginHost(t, &fakeTerminal{tty: true, hidden: "sk-dummy-url"})
	h.Getenv = func(k string) string {
		if k == "MOATLY_LLM_CONTEXT" {
			return "not-a-number"
		}
		return ""
	}
	if err := Login(h, "llm"); err != nil {
		t.Fatal(err)
	}
	if first := strings.SplitN(out.String(), "\n", 2)[0]; first != "API key for the LLM" {
		t.Errorf("1 行目 = %q", first)
	}
}

func TestLogin_前後の空白と改行を取り除いて書く(t *testing.T) {
	h, _ := loginHost(t, &fakeTerminal{tty: true, hidden: "  sk-dummy-trim \t\r\n"})
	if err := Login(h, "llm"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(keyFile(h)); string(got) != "sk-dummy-trim" {
		t.Errorf("キーのファイルの中身が違う（%d バイト。中身は出さない）", len(got))
	}
}

func TestLogin_空なら保存しない(t *testing.T) {
	h, _ := loginHost(t, &fakeTerminal{tty: true, hidden: " \r\n"})
	err := Login(h, "llm")
	if err == nil || err.Error() != "no key was entered; nothing was saved" {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Lstat(keyFile(h)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("キーのファイルができた: %v", err)
	}
}

// saved は、一時のホームにキーを置いておく。
func saved(t *testing.T, h SecretHost, key string) {
	t.Helper()
	p := keyFile(h)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLogin_既にあればyでなければ今のキーを残す(t *testing.T) {
	for _, answer := range []string{"", "n", "no", "x"} {
		term := &fakeTerminal{tty: true, hidden: "sk-dummy-new", lines: []string{answer}}
		h, out := loginHost(t, term)
		saved(t, h, "sk-dummy-old")
		if err := Login(h, "llm"); err != nil {
			t.Fatalf("%q: %v", answer, err)
		}
		if got, _ := os.ReadFile(keyFile(h)); string(got) != "sk-dummy-old" {
			t.Errorf("%q: 今のキーが置き換わった", answer)
		}
		if term.readHidden {
			t.Errorf("%q: 置き換えないのに新しいキーを読んだ", answer)
		}
		if want := "A key is already saved. Replace it? [y/N] Kept the saved key.\n"; out.String() != want {
			t.Errorf("%q: 出力 = %q, want %q", answer, out.String(), want)
		}
	}
}

func TestLogin_既にあってyなら置き換える(t *testing.T) {
	for _, answer := range []string{"y", "Y", "yes", " y "} {
		h, out := loginHost(t, &fakeTerminal{tty: true, hidden: "sk-dummy-new", lines: []string{answer}})
		saved(t, h, "sk-dummy-old")
		if err := Login(h, "llm"); err != nil {
			t.Fatalf("%q: %v", answer, err)
		}
		if got, _ := os.ReadFile(keyFile(h)); string(got) != "sk-dummy-new" {
			t.Errorf("%q: キーが置き換わらない", answer)
		}
		if !strings.HasPrefix(out.String(), "A key is already saved. Replace it? [y/N] API key for the LLM") {
			t.Errorf("%q: 出力 = %q", answer, out.String())
		}
	}
}

func TestLogin_キーの場所がシンボリックリンクなら書かずに止める(t *testing.T) {
	term := &fakeTerminal{tty: true, hidden: "sk-dummy-link", lines: []string{"y"}}
	h, _ := loginHost(t, term)
	target := filepath.Join(h.Home, "elsewhere")
	p := keyFile(h)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	err := Login(h, "llm")
	if err == nil || !strings.Contains(err.Error(), "is a symbolic link") {
		t.Errorf("err = %v, want is a symbolic link", err)
	}
	if term.readHidden {
		t.Error("止めるのにキーを読んだ")
	}
	if fi, _ := os.Lstat(p); fi == nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("リンクが置き換わった")
	}
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		t.Error("リンクの先にキーを書いた")
	}
}

func TestLogin_llmのフォルダがシンボリックリンクなら書かずに止める(t *testing.T) {
	term := &fakeTerminal{tty: true, hidden: "sk-dummy-link"}
	h, _ := loginHost(t, term)
	target := filepath.Join(h.Home, "elsewhere")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(keyFile(h))
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
	err := Login(h, "llm")
	if err == nil || !strings.Contains(err.Error(), "is a symbolic link") {
		t.Errorf("err = %v, want is a symbolic link", err)
	}
	if term.readHidden {
		t.Error("止めるのにキーを読んだ")
	}
	if _, err := os.Lstat(filepath.Join(target, "key")); !errors.Is(err, os.ErrNotExist) {
		t.Error("リンクの先にキーを書いた")
	}
}

func TestLogin_キーの場所がフォルダなら書かずに止める(t *testing.T) {
	term := &fakeTerminal{tty: true, hidden: "sk-dummy-dir", lines: []string{"y"}}
	h, _ := loginHost(t, term)
	if err := os.MkdirAll(keyFile(h), 0o700); err != nil {
		t.Fatal(err)
	}
	err := Login(h, "llm")
	if err == nil || !strings.Contains(err.Error(), "is not a regular file") {
		t.Errorf("err = %v, want is not a regular file", err)
	}
	if term.readHidden {
		t.Error("止めるのにキーを読んだ")
	}
}

func TestLogin_既にあるフォルダの権限が広ければ0700に狭める(t *testing.T) {
	h, _ := loginHost(t, &fakeTerminal{tty: true, hidden: "sk-dummy-perm"})
	dir := filepath.Dir(keyFile(h))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Login(h, "llm"); err != nil {
		t.Fatal(err)
	}
	if m := perm(t, dir); m != 0o700 {
		t.Errorf("フォルダの権限 = %04o, want 0700", m)
	}
}

func TestLogout_キーのファイルを消す(t *testing.T) {
	h, out := loginHost(t, &fakeTerminal{tty: false})
	saved(t, h, "sk-dummy-logout")
	if err := Logout(h, "llm"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(keyFile(h)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("キーのファイルが残った: %v", err)
	}
	if want := "Removed ~/.local/share/moatly/llm/key.\n"; out.String() != want {
		t.Errorf("出力 = %q, want %q", out.String(), want)
	}
}

func TestLogout_キーがなければそう言う(t *testing.T) {
	h, out := loginHost(t, &fakeTerminal{tty: false})
	if err := Logout(h, "llm"); err != nil {
		t.Fatal(err)
	}
	if want := "No key is saved at ~/.local/share/moatly/llm/key.\n"; out.String() != want {
		t.Errorf("出力 = %q, want %q", out.String(), want)
	}
}

func TestLogout_名前はllmとotelだけ(t *testing.T) {
	h, _ := loginHost(t, &fakeTerminal{tty: false})
	saved(t, h, "sk-dummy-logout")
	if err := Logout(h, "kb"); err == nil || err.Error() != `unknown secret "kb" (available: llm, otel)` {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Lstat(keyFile(h)); err != nil {
		t.Errorf("知らない名前なのにキーを消した: %v", err)
	}
}

// runSecretCmd は、args でコマンドを実行し、login・logout に渡された名前を返す。起動が呼ばれたら失敗にする。
func runSecretCmd(t *testing.T, args ...string) (login, logout string, err error) {
	t.Helper()
	cmd := NewCommand(func(launch.Options) error {
		t.Fatalf("起動が呼ばれた: %q", args)
		return nil
	}, func(bool) error { return nil })
	AddLogin(cmd, func(name string, _ bool) error {
		login = name
		return nil
	}, func(name string) error {
		logout = name
		return nil
	})
	cmd.SetOut(&strings.Builder{})
	cmd.SetErr(&strings.Builder{})
	cmd.SetArgs(args)
	err = cmd.Execute()
	return login, logout, err
}

func TestAddLogin_loginとlogoutはサブコマンドが先に取る(t *testing.T) {
	if in, out, err := runSecretCmd(t, "login", "llm"); err != nil || in != "llm" || out != "" {
		t.Errorf("login llm: login = %q, logout = %q, err = %v", in, out, err)
	}
	if in, out, err := runSecretCmd(t, "logout", "llm"); err != nil || in != "" || out != "llm" {
		t.Errorf("logout llm: login = %q, logout = %q, err = %v", in, out, err)
	}
}

func TestAddLogin_名前がなければエラー(t *testing.T) {
	for _, c := range []string{"login", "logout"} {
		in, out, err := runSecretCmd(t, c)
		if err == nil || !strings.Contains(err.Error(), "moatly "+c+" llm") || in != "" || out != "" {
			t.Errorf("%s: login = %q, logout = %q, err = %v", c, in, out, err)
		}
	}
}

func TestLogin_断りの文はErrに書く(t *testing.T) {
	h, out := loginHost(t, &fakeTerminal{tty: false})
	var errOut strings.Builder
	h.Err = &errOut
	if err := Login(h, "llm"); !errors.Is(err, ErrReported) {
		t.Fatalf("err = %v", err)
	}
	if out.Len() != 0 || !strings.HasPrefix(errOut.String(), "error: moatly login must be run by a person in a terminal") {
		t.Errorf("Out = %q, Err = %q", out.String(), errOut.String())
	}
}

func TestLogin_yNの問いでEOFなら今のキーを残す(t *testing.T) {
	term := &fakeTerminal{tty: true, hidden: "sk-dummy-new"} // lines が空なので ReadLine は io.EOF
	h, out := loginHost(t, term)
	saved(t, h, "sk-dummy-old")
	if err := Login(h, "llm"); err != nil {
		t.Fatal(err)
	}
	if term.readHidden || !strings.HasSuffix(out.String(), "Kept the saved key.\n") {
		t.Errorf("出力 = %q, readHidden = %v", out.String(), term.readHidden)
	}
}

func TestLogin_キーの入力でEOFなら保存しない(t *testing.T) {
	h, _ := loginHost(t, &fakeTerminal{tty: true, hiddenErr: io.EOF})
	if err := Login(h, "llm"); err == nil || err.Error() != "no key was entered; nothing was saved" {
		t.Errorf("err = %v", err)
	}
}

func TestLogin_helpにキーの置き場所llm_keyを出す(t *testing.T) {
	cmd := NewCommand(func(launch.Options) error { return nil }, func(bool) error { return nil })
	AddLogin(cmd, func(string, bool) error { return nil }, func(string) error { return nil })
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"login", "--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "<data>/llm/key") || strings.Contains(out.String(), "secrets") {
		t.Errorf("help にキーの置き場所 <data>/llm/key がない:\n%s", out.String())
	}
}
