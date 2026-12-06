package launch

// テストリスト（埋め込んだ定義からイメージを作る）
//   [x] 定義のハッシュは、同じ中身なら同じ、ファイルの中身や名前が変われば変わる
//   [x] 定義を一時のフォルダに書き出せる

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestDefinitionHash_中身が同じなら同じで変われば変わる(t *testing.T) {
	a := fstest.MapFS{"proxy/Containerfile": {Data: []byte("FROM a")}, "proxy/x.sh": {Data: []byte("echo")}}
	b := fstest.MapFS{"proxy/Containerfile": {Data: []byte("FROM a")}, "proxy/x.sh": {Data: []byte("echo")}}
	c := fstest.MapFS{"proxy/Containerfile": {Data: []byte("FROM b")}, "proxy/x.sh": {Data: []byte("echo")}}
	d := fstest.MapFS{"proxy/Containerfile": {Data: []byte("FROM a")}, "proxy/y.sh": {Data: []byte("echo")}}
	h := mustHash(t, a)
	if h != mustHash(t, b) {
		t.Error("同じ中身でハッシュが違う")
	}
	if h == mustHash(t, c) || h == mustHash(t, d) {
		t.Error("中身や名前が違うのにハッシュが同じ")
	}
}

func mustHash(t *testing.T, fsys fstest.MapFS) string {
	t.Helper()
	h, err := DefinitionHash(fsys, "proxy")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestWriteDefinition_一時のフォルダに書き出す(t *testing.T) {
	fsys := fstest.MapFS{"llm/Containerfile": {Data: []byte("FROM a")}, "llm/sub/e.sh": {Data: []byte("echo")}}
	dst := t.TempDir()
	if err := WriteDefinition(fsys, "llm", dst); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"Containerfile": "FROM a", "sub/e.sh": "echo"} {
		if b, err := os.ReadFile(filepath.Join(dst, name)); err != nil || string(b) != want {
			t.Errorf("%s = %q, %v", name, b, err)
		}
	}
}
