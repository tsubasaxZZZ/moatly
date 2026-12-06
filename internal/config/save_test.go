package config

// テストリスト（Save: 設定の保存）
//   [x] 保存したものを Load で読み戻せる
//   [x] ファイルは 0600（前のファイルが 0644 でも）
//   [x] フォルダがなければ 0700 で作る
//   [-] 一時ファイルに書いてから置き換える（0644 のテストで置き換えに切り替えた。残らないことは最初から通るので書かない）

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSave_保存したものをLoadで読み戻せてファイルは0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := Default()
	cfg.Profiles = []string{"redhat"}
	cfg.LLM.RemoteApproved = "https://api.example.com/v1"
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !reflect.DeepEqual(got, cfg) {
		t.Errorf("Load() = %+v, want %+v", got, cfg)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestSave_前のファイルが0644でも0600になる(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("workdir: ro\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, Default()); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestSave_フォルダがなければ0700で作る(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "moatly")
	if err := Save(filepath.Join(dir, "config.yaml"), Default()); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v, want 0700", info.Mode().Perm())
	}
}
