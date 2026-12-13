package launch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// secretWords は、鍵（API キー・MCP のトークン・OpenTelemetry の認証）のフォルダかファイルが使えないときのエラーの文。
// 呼ぶ側ごとに文が違う（どのコマンドで置き直すかを案内する）ので、呼ぶ側から渡す。引数はフォルダかファイルのパス。
type secretWords struct {
	folder  func(dir string) string // フォルダがシンボリックリンク（かフォルダでない）
	regular func(file string) string
	open    func(file string) string // 権限が 0600 より広い
}

// secretMount は、鍵のフォルダ dirs（親から順。無ければ 0700 で作る）の最後のものを、後ろの中継の target に
// 読み取り専用でマウントする指定を返す。フォルダごとマウントするので、鍵を置き直しても（rename）新しい鍵が見える。
// 鍵がまだ無くてもマウントする（あとで置いたものが見える）。
// どれかのフォルダがリンクなら止める（リンクの先をマウントしない）。鍵のファイル file がふつうのファイルでないか、権限が広ければ止める。
func secretMount(dirs []string, file, target string, w secretWords) (sandbox.Mount, error) {
	if err := os.MkdirAll(filepath.Dir(dirs[0]), 0o700); err != nil {
		return sandbox.Mount{}, err
	}
	for _, d := range dirs {
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return sandbox.Mount{}, err
		}
		if di, err := os.Lstat(d); err != nil || !di.IsDir() {
			return sandbox.Mount{}, errors.New(w.folder(d))
		}
	}
	mount := sandbox.Mount{Source: dirs[len(dirs)-1], Target: target, ReadOnly: true}
	fi, err := os.Lstat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return mount, nil
	}
	if err != nil {
		return sandbox.Mount{}, err
	}
	if !fi.Mode().IsRegular() {
		return sandbox.Mount{}, errors.New(w.regular(file))
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return sandbox.Mount{}, errors.New(w.open(file))
	}
	return mount, nil
}

// secretStatus は、鍵のファイル path の状態を、一覧（moatly config・moatly mcp list・doctor）に出す言い方で返す
// （中身は読まない。lstat だけ）。あれば present（token・set など）。使えない状態（権限が広い・ふつうのファイルでない・
// 調べられない）なら ok は false。login は置き直すコマンド。
func secretStatus(lstat func(string) (fs.FileInfo, error), path, present, login string) (status string, ok bool) {
	fi, err := lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "none", true
	case err != nil:
		return "unknown (" + err.Error() + ")", false
	case !fi.Mode().IsRegular():
		return "not a regular file (remove it, then run " + login + ")", false
	case fi.Mode().Perm()&0o077 != 0:
		return fmt.Sprintf("%s (mode %04o; run chmod 600 %s)", present, fi.Mode().Perm(), path), false
	}
	return present, true
}
