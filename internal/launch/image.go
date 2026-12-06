package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// DefinitionHash は、fsys の dir の下のファイル（名前と中身）から作ったハッシュ。
// イメージのラベルに付け、定義が変わったときだけ作り直すのに使う。
func DefinitionHash(fsys fs.FS, dir string) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		// 名前と長さを書いてから中身を書く（区切りがあいまいにならないように）
		fmt.Fprintf(h, "%s\x00%d\x00", p, len(data))
		h.Write(data)
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// WriteDefinition は、fsys の dir の下のファイルを dst に書き出す。
func WriteDefinition(fsys fs.FS, dir, dst string) error {
	return fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p) // p は dir の下なので失敗しない
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if path.Ext(p) == ".sh" {
			mode = 0o755
		}
		return os.WriteFile(target, data, mode)
	})
}

// ImageState は、イメージが今の定義で作られているか。
type ImageState int

const (
	ImagesReady   ImageState = iota // どれも今の定義で作られている
	ImagesMissing                   // まだ 1 つも作られていない
	ImagesStale                     // 無いもの・古いものがある
)

// ImagesStatus は、起動に使うイメージ（3 つの土台と、プロファイルで重ねるもの）が今の定義で作られているかを、
// ラベルを読むだけで確かめる。作らない・消さない。
func (e Ensurer) ImagesStatus(l ProfileLayers) (ImageState, error) {
	var want [][2]string // イメージの名前とハッシュ
	for _, img := range []struct{ tag, dir string }{{ProxyImage, "proxy"}, {RelayImage, "llm"}, {AgentImage, "agent"}} {
		hash, err := DefinitionHash(e.Defs, img.dir)
		if err != nil {
			return 0, err
		}
		want = append(want, [2]string{img.tag, hash})
	}
	if len(l.Packages) > 0 || len(l.Tools) > 0 || len(l.Containerfiles) > 0 {
		h := l.Hash(want[2][1])
		want = append(want, [2]string{AgentImage + ":" + h, h})
	}
	found, current := 0, 0
	for _, w := range want {
		out, err := e.Eng.Output(e.RT.ImageLabelArgs(w[0], HashLabel)...)
		if err != nil {
			continue // イメージが無い
		}
		found++
		if strings.TrimSpace(out) == w[1] {
			current++
		}
	}
	switch {
	case found == 0:
		return ImagesMissing, nil
	case current < len(want):
		return ImagesStale, nil
	}
	return ImagesReady, nil
}
