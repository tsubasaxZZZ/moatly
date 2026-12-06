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

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/launch"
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
	exists, err := keyExists(p)
	if err != nil {
		return err
	}
	if exists {
		fmt.Fprint(h.Out, "A key is already saved. Replace it? [y/N] ")
		answer, err := h.In.ReadLine()
		if err != nil && !errors.Is(err, io.EOF) { // EOF（Ctrl-D）は答えなし＝N
			return err
		}
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(h.Out, "Kept the saved key.")
			return nil
		}
	}
	fmt.Fprintf(h.Out, "API key for the LLM%s\n(input is hidden; press Enter when done): ", h.llmAt())
	key, err := h.In.ReadHidden()
	fmt.Fprintln(h.Out)                        // 隠した入力では Enter が画面に出ないので、改行する
	if err != nil && !errors.Is(err, io.EOF) { // EOF（Ctrl-D）は何も入っていないのと同じ
		return err
	}
	key = bytes.TrimSpace(key)
	if len(key) == 0 {
		return errors.New("no key was entered; nothing was saved")
	}
	if err := saveKey(p, key); err != nil {
		return err
	}
	fmt.Fprintf(h.Out, "Saved to %s (mode 0600).\nOnly the LLM relay reads it. The agent never sees the key.\n", short(h.Home, p))
	return nil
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

// keyExists は、キーのファイル p があるかを確かめる。p や、そのフォルダがシンボリックリンクなら、
// リンクの先（どこか分からない場所）に書かないように止める。
func keyExists(p string) (bool, error) {
	for _, q := range []string{filepath.Dir(p), p} {
		fi, err := os.Lstat(q)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			return false, fmt.Errorf("%s is a symbolic link; nothing was saved (remove the link, then run moatly login llm again)", q)
		}
		if q == p && !fi.Mode().IsRegular() {
			return false, fmt.Errorf("%s is not a regular file; nothing was saved (remove it, then run moatly login llm again)", q)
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
