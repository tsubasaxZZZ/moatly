package config

// テストリスト（ProfileDir: ~/.config/moatly/profiles/<名前>.yaml と組み込みのプロファイル）
//   [x] <名前>.yaml を読める
//   [x] ないプロファイルは ok が false
//   [x] 知らないフィールドはエラー
//   [x] 名前に / や .. を含むものは読まない（フォルダの外を読ませない）
//   [x] 組み込みのプロファイルも名前で探せる
//   [x] 使える名前の一覧は、フォルダの *.yaml と組み込みを合わせたもの
//   [x] フォルダがなくても一覧は組み込みだけで返る

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestProfileDir_名前のyamlを読める(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "redhat.yaml"), "egress:\n  - docs.redhat.com:443\n")
	p, ok, err := ProfileDir{Dir: dir}.Profile("redhat")
	if err != nil || !ok {
		t.Fatalf("Profile() ok = %v, error = %v", ok, err)
	}
	want := Profile{Egress: []string{"docs.redhat.com:443"}}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("Profile() = %+v, want %+v", p, want)
	}
}

func TestProfileDir_ないプロファイルはokがfalse(t *testing.T) {
	_, ok, err := ProfileDir{Dir: t.TempDir()}.Profile("nope")
	if err != nil || ok {
		t.Errorf("Profile() ok = %v, error = %v, want false, nil", ok, err)
	}
}

func TestProfileDir_知らないフィールドはエラー(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "x.yaml"), "egres:\n  - a.example.com:443\n")
	if _, _, err := (ProfileDir{Dir: dir}).Profile("x"); err == nil {
		t.Error("Profile() error = nil, want error")
	}
}

func TestProfileDir_名前にスラッシュやドットドットを含むものは読まない(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "profiles")
	writeFile(t, filepath.Join(root, "outside.yaml"), "egress:\n  - evil.example.com:443\n")
	writeFile(t, filepath.Join(dir, "sub", "x.yaml"), "egress:\n  - evil.example.com:443\n")
	for _, name := range []string{"../outside", "sub/x", "", ".hidden"} {
		if _, ok, err := (ProfileDir{Dir: dir}).Profile(name); ok || err == nil {
			t.Errorf("Profile(%q) ok = %v, error = %v, want false and error", name, ok, err)
		}
	}
}

func TestProfileDir_組み込みのプロファイルも名前で探せる(t *testing.T) {
	builtin := map[string]Profile{"redhat": {Egress: []string{"docs.redhat.com:443"}}}
	p, ok, err := ProfileDir{Dir: t.TempDir(), Builtin: builtin}.Profile("redhat")
	if err != nil || !ok {
		t.Fatalf("Profile() ok = %v, error = %v", ok, err)
	}
	if !reflect.DeepEqual(p, builtin["redhat"]) {
		t.Errorf("Profile() = %+v", p)
	}
}

func TestProfileDir_使える名前の一覧はフォルダのyamlと組み込みを合わせたもの(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "github.yaml"), "")
	writeFile(t, filepath.Join(dir, "redhat.yaml"), "")
	writeFile(t, filepath.Join(dir, "notes.txt"), "")
	builtin := map[string]Profile{"redhat": {}, "pypi": {}}
	got, err := ProfileDir{Dir: dir, Builtin: builtin}.Names()
	if err != nil {
		t.Fatalf("Names() error = %v", err)
	}
	want := []string{"github", "pypi", "redhat"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
}

func TestProfileDir_フォルダがなくても一覧は組み込みだけで返る(t *testing.T) {
	d := ProfileDir{Dir: filepath.Join(t.TempDir(), "none"), Builtin: map[string]Profile{"pypi": {}}}
	got, err := d.Names()
	if err != nil {
		t.Fatalf("Names() error = %v", err)
	}
	if !reflect.DeepEqual(got, []string{"pypi"}) {
		t.Errorf("Names() = %v", got)
	}
}
