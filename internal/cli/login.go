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

// Login は、秘密（今は llm の API キーだけ）を人に打ち込んでもらい、置き場所に保存する。
func Login(h SecretHost, name string) error {
	if err := knownSecret(name); err != nil {
		return err
	}
	if !h.In.IsTerminal() {
		// キーがスクリプトや AI のエージェントを通らないように、人が端末で打つときだけ受け付ける
		fmt.Fprint(h.Err, "error: moatly login must be run by a person in a terminal\n(an API key should not pass through scripts or AI agents)\n")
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

// askSecret は、秘密（API キー・MCP のトークン）を人に打ち込んでもらい、p に 0600 で保存する（端末かは呼ぶ側が確かめる）。
// 既にあれば replace の問いで確かめ、y でなければ kept を出して保存しない（saved は false）。
// p やフォルダ（dirs も）がシンボリックリンクなら、書かずに止める（retry は案内に出す命令）。
func (h SecretHost) askSecret(p, retry, replace, kept, prompt, empty string, dirs ...string) (saved bool, err error) {
	exists, err := keyExists(p, retry, dirs...)
	if err != nil {
		return false, err
	}
	if exists {
		fmt.Fprint(h.Out, replace+" [y/N] ")
		answer, err := h.In.ReadLine()
		if err != nil && !errors.Is(err, io.EOF) { // EOF（Ctrl-D）は答えなし＝N
			return false, err
		}
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(h.Out, kept)
			return false, nil
		}
	}
	fmt.Fprintf(h.Out, "%s\n(input is hidden; press Enter when done): ", prompt)
	key, err := h.In.ReadHidden()
	fmt.Fprintln(h.Out)                        // 隠した入力では Enter が画面に出ないので、改行する
	if err != nil && !errors.Is(err, io.EOF) { // EOF（Ctrl-D）は何も入っていないのと同じ
		return false, err
	}
	key = bytes.TrimSpace(key)
	if len(key) == 0 {
		return false, errors.New(empty)
	}
	if err := saveKey(p, key); err != nil {
		return false, err
	}
	return true, nil
}

// knownSecret は、login・logout のあとの名前が知っているものかを確かめる（今は llm だけ。将来ほかを足す）。
func knownSecret(name string) error {
	if name != "llm" {
		return fmt.Errorf("unknown secret %q (available: llm)", name)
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
	err := os.Remove(p)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(h.Out, "No key is saved at %s.\n", short(h.Home, p))
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(h.Out, "Removed %s.\n", short(h.Home, p))
	return nil
}

// AddLogin は、moatly login <名前>・moatly logout <名前> を cmd に足す。
func AddLogin(cmd *cobra.Command, login, logout func(name string) error) {
	// oneSecret は、名前を 1 つだけ受け付ける（なければ使い方を案内する）。
	oneSecret := func(use string) cobra.PositionalArgs {
		return func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("say which secret: moatly %s llm", use)
			}
			return nil
		}
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "login llm",
		Short: "Save the API key for your LLM (you type it in; the agent never sees it)",
		Long: `Save the API key for your LLM. You type the key in a terminal (the input is hidden).
It is saved to <data>/llm/key with mode 0600, in a folder with mode 0700 (see moatly config for <data>).
Only the LLM relay reads it; the agent never sees the key.
This must be run by a person: it refuses input that does not come from a terminal.
The LLM URL, model and remote_approved stay in the settings file.`,
		Args: oneSecret("login"),
		RunE: func(_ *cobra.Command, args []string) error {
			return login(args[0])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "logout llm",
		Short: "Remove the saved API key for your LLM",
		Args:  oneSecret("logout"),
		RunE: func(_ *cobra.Command, args []string) error {
			return logout(args[0])
		},
	})
	cmd.Example += "\n  moatly login llm             save the API key for your LLM (asks for it; input is hidden)"
}
