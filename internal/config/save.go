package config

import (
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// Save は設定を保存する。ファイルは 0600。
// 途中で止まっても壊れたファイルを残さないよう、同じフォルダの一時ファイルに書いてから置き換える。
func Save(path string, cfg Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.yaml") // CreateTemp は 0600 で作る
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // 置き換えたあとは何もしない
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
