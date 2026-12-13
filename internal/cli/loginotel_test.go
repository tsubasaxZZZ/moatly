package cli

// テストリスト（moatly login otel [--bearer] / moatly logout otel）
//   [x] 端末でなければ断る（何も読まない・何も書かない）
//   [x] 既定（Basic）: 公開キーを見える形で、秘密キーを隠した入力で読み、Basic base64(公開キー:秘密キー) を <data>/otel/auth に 0600 で書く
//   [x] 案内に、設定の otel.endpoint を出す
//   [x] --bearer: トークンを隠した入力で読み、Bearer <トークン> を書く
//   [x] 公開キー・秘密キー・トークンが空なら保存しない
//   [x] 公開キーに : があれば保存しない（Basic の決まり）
//   [x] トークンに中継が受け付けない文字があれば保存しない
//   [x] 既にあれば Replace them? [y/N] で確かめる。y でなければ今のものを残す
//   [x] 認証の場所がシンボリックリンクなら、書かずに止める
//   [x] logout otel は認証のファイルを消す。無ければそう言う（文は前と同じ）
//   [x] login・logout の名前に otel を使える（unknown secret の一覧にも出る）
//   [x] moatly login otel --bearer は bearer を渡す。--bearer は otel にだけ使える

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

// otelAuthFile は、一時のホームの OpenTelemetry の認証の場所。
func otelAuthFile(h SecretHost) string {
	return filepath.Join(h.Home, ".local", "share", "moatly", "otel", "auth")
}

func TestLoginOTel_端末でなければ断る(t *testing.T) {
	term := &fakeTerminal{tty: false, hidden: "sk-lf-pipe", lines: []string{"pk-lf-pipe"}}
	h, out := loginHost(t, term)
	if err := Login(h, "otel"); !errors.Is(err, ErrReported) {
		t.Fatalf("err = %v, want ErrReported", err)
	}
	if term.readHidden || len(term.lines) != 1 || !strings.Contains(out.String(), "must be run by a person in a terminal") {
		t.Errorf("出力 = %q, readHidden = %v, lines = %q", out.String(), term.readHidden, term.lines)
	}
	if _, err := os.Lstat(otelAuthFile(h)); err == nil {
		t.Error("書いた")
	}
}

func TestLoginOTel_公開キーと秘密キーからBasicを作り0600で書く(t *testing.T) {
	term := &fakeTerminal{tty: true, hidden: " sk-lf-dummy \n", lines: []string{" pk-lf-dummy "}}
	h, _ := loginHost(t, term)
	if err := Login(h, "otel"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(otelAuthFile(h))
	if err != nil {
		t.Fatal(err)
	}
	if want := "Basic " + base64.StdEncoding.EncodeToString([]byte("pk-lf-dummy:sk-lf-dummy")); string(b) != want {
		t.Errorf("auth = %q, want %q", b, want)
	}
	fi, _ := os.Stat(otelAuthFile(h))
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
}

func TestLoginOTel_案内に設定のotelのendpointを出す(t *testing.T) {
	h, out := loginHost(t, &fakeTerminal{tty: true, hidden: "sk", lines: []string{"pk"}})
	cfg := filepath.Join(h.Home, ".config", "moatly", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("otel:\n  endpoint: http://localhost:3000/api/public/otel\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Login(h, "otel"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "endpoint at http://localhost:3000/api/public/otel: ") {
		t.Errorf("出力 = %q", out.String())
	}
}

func TestLoginOTel_bearerならトークンを隠した入力で読みBearerを書く(t *testing.T) {
	term := &fakeTerminal{tty: true, hidden: "tok-dummy.1\n", lines: []string{"not-read"}}
	h, _ := loginHost(t, term)
	if err := LoginOTel(h, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(otelAuthFile(h)); string(b) != "Bearer tok-dummy.1" {
		t.Errorf("auth = %q", b)
	}
	if len(term.lines) != 1 {
		t.Error("公開キーを聞いた")
	}
}

func TestLoginOTel_空や形の違う入力なら保存しない(t *testing.T) {
	for _, c := range []struct {
		name   string
		bearer bool
		pk, sk string
		want   string
	}{
		{"公開キーが空", false, " ", "sk", "no public key was entered"},
		{"秘密キーが空", false, "pk", " ", "no secret key was entered"},
		{"公開キーに :", false, "pk:x", "sk", "must not contain :"},
		{"トークンが空", true, "", " ", "no token was entered"},
		{"トークンに空白", true, "", "a b", "may contain only"},
		{"トークンに改行", true, "", "a\nX-Evil: 1", "may contain only"},
	} {
		h, _ := loginHost(t, &fakeTerminal{tty: true, hidden: c.sk, lines: []string{c.pk}})
		err := LoginOTel(h, c.bearer)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
		if _, err := os.Lstat(otelAuthFile(h)); err == nil {
			t.Errorf("%s: 書いた", c.name)
		}
	}
}

func TestLoginOTel_既にあればyでなければ今のものを残す(t *testing.T) {
	term := &fakeTerminal{tty: true, hidden: "sk-new", lines: []string{"n", "pk-new"}}
	h, out := loginHost(t, term)
	if err := os.MkdirAll(filepath.Dir(otelAuthFile(h)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otelAuthFile(h), []byte("Bearer old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Login(h, "otel"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(otelAuthFile(h)); string(b) != "Bearer old" || term.readHidden ||
		!strings.Contains(out.String(), "Replace them? [y/N]") {
		t.Errorf("auth = %q, 出力 = %q", b, out.String())
	}
	term.lines, term.readHidden = []string{"y", "pk-new"}, false
	if err := Login(h, "otel"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(otelAuthFile(h)); !strings.HasPrefix(string(b), "Basic ") {
		t.Errorf("y: auth = %q", b)
	}
}

func TestLoginOTel_認証の場所がシンボリックリンクなら書かずに止める(t *testing.T) {
	h, _ := loginHost(t, &fakeTerminal{tty: true, hidden: "sk", lines: []string{"pk"}})
	dir := filepath.Dir(otelAuthFile(h))
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if err := os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
	if err := Login(h, "otel"); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(target, "auth")); err == nil {
		t.Error("リンクの先に書いた")
	}
}

func TestLogoutOTel_認証のファイルを消す(t *testing.T) {
	h, out := loginHost(t, &fakeTerminal{})
	if err := os.MkdirAll(filepath.Dir(otelAuthFile(h)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otelAuthFile(h), []byte("Bearer t"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Logout(h, "otel"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(otelAuthFile(h)); err == nil || !strings.Contains(out.String(), "Removed") {
		t.Errorf("消していない: %q", out.String())
	}
}

func TestLogoutOTel_認証が無ければそう言う(t *testing.T) {
	h, out := loginHost(t, &fakeTerminal{})
	if err := Logout(h, "otel"); err != nil {
		t.Fatal(err)
	}
	if want := "No OpenTelemetry credentials are saved at ~/.local/share/moatly/otel/auth.\n"; out.String() != want {
		t.Errorf("out = %q, want %q", out.String(), want)
	}
}

// runOTelCmd は、args でコマンドを実行し、login に渡された名前と bearer を返す。
func runOTelCmd(t *testing.T, args ...string) (name string, bearer bool, err error) {
	t.Helper()
	cmd := NewCommand(func(launch.Options) error {
		t.Fatalf("起動が呼ばれた: %q", args)
		return nil
	}, func(bool) error { return nil })
	AddLogin(cmd, func(n string, b bool) error {
		name, bearer = n, b
		return nil
	}, func(string) error { return nil })
	cmd.SetOut(&strings.Builder{})
	cmd.SetErr(&strings.Builder{})
	cmd.SetArgs(args)
	err = cmd.Execute()
	return name, bearer, err
}

func TestAddLogin_loginotelのbearerを渡しbearerはotelにだけ使える(t *testing.T) {
	if n, b, err := runOTelCmd(t, "login", "otel"); err != nil || n != "otel" || b {
		t.Errorf("login otel: %q %v %v", n, b, err)
	}
	if n, b, err := runOTelCmd(t, "login", "otel", "--bearer"); err != nil || n != "otel" || !b {
		t.Errorf("login otel --bearer: %q %v %v", n, b, err)
	}
	if n, _, err := runOTelCmd(t, "login", "llm", "--bearer"); err == nil || n != "" || !strings.Contains(err.Error(), "--bearer") {
		t.Errorf("login llm --bearer: %q %v", n, err)
	}
}
