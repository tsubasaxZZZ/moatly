package cli

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/spf13/cobra"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/launch"
	"github.com/tsubasaxZZZ/moatly/internal/mcpauth"
)

// ErrReported は、エラーの文をもう書いた（呼び出し元は終了コード 1 にするだけ）。
var ErrReported = errors.New("error already reported")

// Terminal は、人がキーを打ち込む端末。単体テストでは偽物に差し替える。
type Terminal interface {
	IsTerminal() bool            // 標準入力が端末か
	ReadHidden() ([]byte, error) // 画面に出さずに 1 行読む
	ReadLine() (string, error)   // 1 行読む（y/N の答え）
}

// SecretHost は、moatly login・logout が触る外の世界。
type SecretHost struct {
	Getenv func(string) string
	Home   string
	In     Terminal
	Out    io.Writer // 案内と結果
	Err    io.Writer // 断りの文
	// MCPAuth は、MCP のサーバーへの問い合わせとブラウザでのサインイン（nil なら問い合わせない）
	MCPAuth MCPAuth
	// Now は今の時刻（moatly mcp list の期限の目安）。nil なら time.Now
	Now func() time.Time
}

func (h SecretHost) now() time.Time {
	if h.Now == nil {
		return time.Now()
	}
	return h.Now()
}

// MCPAuth は、MCP のサーバーがサインインを求めるかの問い合わせと、ブラウザでのサインイン。
type MCPAuth interface {
	Probe(url string) (mcpauth.Challenge401, error)
	SignIn(url string, s mcpauth.Store) error
}

// Login は、秘密（llm の API キー、otel の認証）を人に打ち込んでもらい、置き場所に保存する。
// otel は Basic（公開キーと秘密キー）で聞く（Bearer は LoginOTel）。
func Login(h SecretHost, name string) error {
	if err := knownSecret(name); err != nil {
		return err
	}
	if name == "otel" {
		return LoginOTel(h, false)
	}
	if !h.refuseNonTerminal() {
		return ErrReported
	}
	p := launch.KeyPath(launch.DataDir(h.Getenv, h.Home))
	saved, err := h.askSecret(p, "moatly login llm", "A key is already saved. Replace it?", "Kept the saved key.",
		fmt.Sprintf("API key for the LLM%s", h.llmAt()), "no key was entered; nothing was saved")
	if err != nil || !saved {
		return err
	}
	fmt.Fprintf(h.Out, "Saved to %s (mode 0600).\nOnly the LLM relay reads it. The agent never sees the key.\n", short(h.Home, p))
	return nil
}

// refuseNonTerminal は、標準入力が端末でなければ断りの文を書いて false を返す。
// 秘密がスクリプトや AI のエージェントを通らないように、人が端末で打つときだけ受け付ける。
func (h SecretHost) refuseNonTerminal() bool {
	if h.In.IsTerminal() {
		return true
	}
	fmt.Fprint(h.Err, "error: moatly login must be run by a person in a terminal\n(an API key should not pass through scripts or AI agents)\n")
	return false
}

// askSecret は、秘密（API キー・MCP のトークン）を人に打ち込んでもらい、p に 0600 で保存する（端末かは呼ぶ側が確かめる）。
// 既にあれば replace の問いで確かめ、y でなければ kept を出して保存しない（saved は false）。
// p やフォルダ（dirs も）がシンボリックリンクなら、書かずに止める（retry は案内に出す命令）。
func (h SecretHost) askSecret(p, retry, replace, kept, prompt, empty string, dirs ...string) (saved bool, err error) {
	if ok, err := h.confirmReplace(p, retry, replace, kept, dirs...); !ok || err != nil {
		return false, err
	}
	key, err := h.readHidden(prompt, empty)
	if err != nil {
		return false, err
	}
	if err := saveKey(p, key); err != nil {
		return false, err
	}
	return true, nil
}

// confirmReplace は、秘密のファイル p が既にあれば replace の問いで確かめる。y でなければ kept を出して false を返す（無ければ true）。
// p やフォルダ（dirs も）がシンボリックリンクなら、止める（retry は案内に出す命令）。
func (h SecretHost) confirmReplace(p, retry, replace, kept string, dirs ...string) (bool, error) {
	exists, err := keyExists(p, retry, dirs...)
	if err != nil || !exists {
		return err == nil, err
	}
	fmt.Fprint(h.Out, replace+" [y/N] ")
	answer, err := h.In.ReadLine()
	if err != nil && !errors.Is(err, io.EOF) { // EOF（Ctrl-D）は答えなし＝N
		return false, err
	}
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
		fmt.Fprintln(h.Out, kept)
		return false, nil
	}
	return true, nil
}

// readHidden は、prompt を出して、画面に出さずに 1 行読む（前後の空白を除く）。空なら empty のエラー。
func (h SecretHost) readHidden(prompt, empty string) ([]byte, error) {
	fmt.Fprintf(h.Out, "%s\n(input is hidden; press Enter when done): ", prompt)
	key, err := h.In.ReadHidden()
	fmt.Fprintln(h.Out)                        // 隠した入力では Enter が画面に出ないので、改行する
	if err != nil && !errors.Is(err, io.EOF) { // EOF（Ctrl-D）は何も入っていないのと同じ
		return nil, err
	}
	key = bytes.TrimSpace(key)
	if len(key) == 0 {
		return nil, errors.New(empty)
	}
	return key, nil
}

// knownSecret は、login・logout のあとの名前が知っているものかを確かめる（今は llm だけ。将来ほかを足す）。
func knownSecret(name string) error {
	if name != "llm" && name != "otel" {
		return fmt.Errorf("unknown secret %q (available: llm, otel)", name)
	}
	return nil
}

// saveKey は、キーを p に 0600 で書く（フォルダは 0700）。途中で止まっても半端なファイルを残さないよう、
// 同じフォルダの一時のファイルに書いてから置き換える。
func saveKey(p string, key []byte) error {
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // 既にあったフォルダの権限が広くても、ほかの人に見せない
		return err
	}
	f, err := os.CreateTemp(dir, ".key-*") // 0600 で作られる
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // 置き換えたあとは無いので、消すのは失敗したときだけ
	if _, err := f.Write(key); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// llmAt は、案内に添える「 at <llm.url>」。設定を読めなければ空（キーの保存は設定と別に進められる）。
func (h SecretHost) llmAt() string {
	p, err := config.Path(h.Getenv, h.Home)
	if err != nil {
		return ""
	}
	cfg, err := config.Load(p)
	if err == nil {
		cfg, err = config.ApplyEnv(cfg, h.Getenv)
	}
	if err != nil {
		return ""
	}
	return " at " + cfg.LLM.URL
}

// keyExists は、秘密のファイル p があるかを確かめる。dirs・p のフォルダ・p のどれかがシンボリックリンクなら、
// リンクの先（どこか分からない場所）に書かないように止める（retry は、直したあとに打つ命令）。
func keyExists(p, retry string, dirs ...string) (bool, error) {
	for _, q := range append(append(dirs, filepath.Dir(p)), p) {
		fi, err := os.Lstat(q)
		if errors.Is(err, fs.ErrNotExist) {
			if q == p {
				return false, nil
			}
			continue
		}
		if err != nil {
			return false, err
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			return false, fmt.Errorf("%s is a symbolic link; nothing was saved (remove the link, then run %s again)", q, retry)
		}
		if q == p && !fi.Mode().IsRegular() {
			return false, fmt.Errorf("%s is not a regular file; nothing was saved (remove it, then run %s again)", q, retry)
		}
	}
	return true, nil
}

// Logout は、保存した秘密（今は llm の API キーだけ）を消す。
func Logout(h SecretHost, name string) error {
	if err := knownSecret(name); err != nil {
		return err
	}
	p := launch.KeyPath(launch.DataDir(h.Getenv, h.Home))
	what := "key"
	if name == "otel" {
		p, what = launch.OTelAuthPath(launch.DataDir(h.Getenv, h.Home)), "OpenTelemetry credentials are"
	}
	err := os.Remove(p)
	if errors.Is(err, fs.ErrNotExist) {
		if name == "otel" {
			fmt.Fprintf(h.Out, "No %s saved at %s.\n", what, short(h.Home, p))
			return nil
		}
		fmt.Fprintf(h.Out, "No key is saved at %s.\n", short(h.Home, p))
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(h.Out, "Removed %s.\n", short(h.Home, p))
	return nil
}

// AddLogin は、moatly login <名前> [--bearer]・moatly logout <名前> を cmd に足す。--bearer は otel にだけ使える。
func AddLogin(cmd *cobra.Command, login func(name string, bearer bool) error, logout func(name string) error) {
	// oneSecret は、名前を 1 つだけ受け付ける（なければ使い方を案内する）。
	oneSecret := func(use string) cobra.PositionalArgs {
		return func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("say which secret: moatly %s llm (or otel)", use)
			}
			return nil
		}
	}
	var bearer bool
	in := &cobra.Command{
		Use:   "login llm|otel [--bearer]",
		Short: "Save the API key for your LLM, or the credentials for your OpenTelemetry endpoint (you type them in; the agent never sees them)",
		Long: `Save a secret. You type it in a terminal (secret input is hidden).
This must be run by a person: it refuses input that does not come from a terminal.
Only the relay that needs it reads it; the agent never sees it. See moatly config for <data>.

  moatly login llm             the API key for your LLM, saved to <data>/llm/key
  moatly login otel            the public key (user name) and secret key (password) for your
                               OpenTelemetry endpoint (such as Langfuse), sent as Basic
                               authentication; saved to <data>/otel/auth
  moatly login otel --bearer   a bearer token for your OpenTelemetry endpoint instead

Files have mode 0600, in folders with mode 0700. The LLM URL, model and remote_approved,
and the otel endpoint, stay in the settings file.`,
		Args: oneSecret("login"),
		RunE: func(_ *cobra.Command, args []string) error {
			if bearer && args[0] != "otel" {
				return fmt.Errorf("--bearer can be used only with moatly login otel")
			}
			return login(args[0], bearer)
		},
	}
	in.Flags().BoolVar(&bearer, "bearer", false, "with otel: save a bearer token instead of a public and secret key")
	cmd.AddCommand(in)
	cmd.AddCommand(&cobra.Command{
		Use:   "logout llm|otel",
		Short: "Remove the saved API key for your LLM, or the credentials for your OpenTelemetry endpoint",
		Args:  oneSecret("logout"),
		RunE: func(_ *cobra.Command, args []string) error {
			return logout(args[0])
		},
	})
	cmd.Example += "\n  moatly login llm             save the API key for your LLM (asks for it; input is hidden)"
}
