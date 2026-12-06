package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// profileName はプロファイルの名前に使える形。/ や .. でフォルダの外を読ませない。
var profileName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// ValidateProfileName は、プロファイルの名前が使える形かを確かめる（フォルダの外を読ませない・書かせない）。
func ValidateProfileName(name string) error {
	if !profileName.MatchString(name) {
		return fmt.Errorf("invalid profile name %q (use a-z, 0-9, - and _)", name)
	}
	return nil
}

// ProfileDir は、ユーザーの設定のフォルダ（~/.config/moatly/profiles）にあるプロファイルと、組み込みのプロファイル。
type ProfileDir struct {
	Dir     string
	Builtin map[string]Profile
}

// Profile は名前でプロファイルを探す。
func (d ProfileDir) Profile(name string) (Profile, bool, error) {
	if err := ValidateProfileName(name); err != nil {
		return Profile{}, false, err
	}
	f, err := os.Open(filepath.Join(d.Dir, name+".yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		// フォルダになければ組み込みを探す（同じ名前ならユーザーのフォルダのものが先）
		p, ok := d.Builtin[name]
		return p, ok, nil
	}
	if err != nil {
		return Profile{}, false, err
	}
	defer f.Close()
	var p Profile
	if err := decodeStrict(f, &p); err != nil {
		return Profile{}, false, err
	}
	if p.Containerfile != "" && !filepath.IsAbs(p.Containerfile) {
		// 相対パスはプロファイルのフォルダから（作業フォルダからではない）
		p.Containerfile = filepath.Join(d.Dir, p.Containerfile)
	}
	return p, true, nil
}

// Location は、プロファイルを置くファイルの場所（知らない名前のエラーの案内に使う）。
func (d ProfileDir) Location() string {
	return filepath.Join(d.Dir, "<name>.yaml")
}

// Names は使える名前の一覧。
func (d ProfileDir) Names() ([]string, error) {
	var names []string
	for n := range d.Builtin {
		names = append(names, n)
	}
	entries, err := os.ReadDir(d.Dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".yaml")
		if ok && !e.IsDir() && profileName.MatchString(n) && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names, nil
}
