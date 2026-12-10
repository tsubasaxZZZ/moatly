package config

// テストリスト（ユーザーの設定とプロファイルから、実際に使う設定を決める）
// このファイルは設定ファイル（Load・Path）。ほかは resolve_test・profiles_test・llm_test・env_test・save_test。
//   [x] 設定ファイルがなければ初期値（workdir ro・runtime auto・agent goose・llm は Ollama・profiles なし）
//   [x] 設定ファイルの場所は MOATLY_CONFIG → $XDG_CONFIG_HOME/moatly/config.yaml → ~/.config/moatly/config.yaml
//   [x] XDG_CONFIG_HOME が相対パスなら使わない（XDG の決まり）
//   [x] 作業フォルダに置いた設定は読まない: 相対パスの MOATLY_CONFIG を拒む
//       （Path は作業フォルダを見ないので、./.moatly.yaml を置いても読まないことは最初から満たす。テストは書かない）
//   [x] 設定ファイルに書いた値が読める（書いていない値は初期値のまま）
//   [x] 空の設定ファイルは初期値
//   [x] 設定ファイルの知らないフィールドはエラー
//   [x] workdir・runtime の値が知らないものならエラー
//   [x] runtime が apple などのときは、未対応で podman か docker を使うよう伝える
//   [x] llm.insecure_skip_verify: true が読める（書かなければ false。証明書を確かめない、は人が選ぶ）
//   [x] llm.insecure_skip_verify は https の llm.url にだけ書ける（http には確かめる証明書がない。書き間違いに気づかせる）
//   [x] llm.ca_file（LLM の証明書を確かめるのに足す CA の PEM のファイル）が読める。絶対パスはそのまま。書かなければ空
//   [x] llm.ca_file の相対パスは、設定ファイルのフォルダからの相対（プロファイルの containerfile と同じ考え）
//   [x] llm.ca_file の ~ で始まるパスは断る（~ は展開しない。黙って <設定のフォルダ>/~/… を探さない）
//   [x] llm.ca_file は https の llm.url にだけ書ける
//   [x] llm.ca_file と llm.insecure_skip_verify: true を両方書いたら誤り（確かめない設定が黙って勝たない）
//   [-] llm.context が 0 以下ならエラー（env_test で入れた validate を Load も使うので最初から通る。テストは書かない）

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoad_設定ファイルがなければ初期値(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := Config{
		Workdir: "ro",
		Runtime: "auto",
		Agent:   "goose",
		LLM: LLM{
			URL:     "http://localhost:11434/v1",
			Model:   "qwen3-coder:30b",
			Context: 32768,
		},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("Load() = %+v, want %+v", cfg, want)
	}
}

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestPath_設定ファイルの場所はMOATLY_CONFIGが最優先(t *testing.T) {
	got := mustPath(t, envOf(map[string]string{
		"MOATLY_CONFIG":   "/etc/x/a.yaml",
		"XDG_CONFIG_HOME": "/xdg",
	}), "/home/u")
	if got != "/etc/x/a.yaml" {
		t.Errorf("Path() = %q", got)
	}
}

func TestPath_MOATLY_CONFIGがなければXDG_CONFIG_HOMEの下(t *testing.T) {
	got := mustPath(t, envOf(map[string]string{"XDG_CONFIG_HOME": "/xdg"}), "/home/u")
	if got != "/xdg/moatly/config.yaml" {
		t.Errorf("Path() = %q", got)
	}
}

func TestPath_どちらもなければホームの下の_config(t *testing.T) {
	got := mustPath(t, envOf(nil), "/home/u")
	if got != "/home/u/.config/moatly/config.yaml" {
		t.Errorf("Path() = %q", got)
	}
}

func TestPath_XDG_CONFIG_HOMEが相対パスなら使わない(t *testing.T) {
	got := mustPath(t, envOf(map[string]string{"XDG_CONFIG_HOME": "rel"}), "/home/u")
	if got != "/home/u/.config/moatly/config.yaml" {
		t.Errorf("Path() = %q", got)
	}
}

func TestPath_MOATLY_CONFIGが相対パスならエラー_作業フォルダの設定を読まないため(t *testing.T) {
	_, err := Path(envOf(map[string]string{"MOATLY_CONFIG": ".moatly.yaml"}), "/home/u")
	if err == nil {
		t.Fatal("Path() error = nil, want error")
	}
}

func mustPath(t *testing.T, getenv func(string) string, home string) string {
	t.Helper()
	p, err := Path(getenv, home)
	if err != nil {
		t.Fatalf("Path() error = %v", err)
	}
	return p
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoad_書いた値が読めて書いていない値は初期値のまま(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "workdir: rw\nllm:\n  model: llama3\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := Default()
	want.Workdir = "rw"
	want.LLM.Model = "llama3"
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("Load() = %+v, want %+v", cfg, want)
	}
}

func TestLoad_知らないフィールドはエラー(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "workdri: rw\n")
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "workdri") {
		t.Fatalf("Load() error = %v, want error naming workdri", err)
	}
}

func TestLoad_空の設定ファイルは初期値(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Errorf("Load() = %+v", cfg)
	}
}

func TestLoad_workdirとruntimeの知らない値はエラー(t *testing.T) {
	for _, body := range []string{"workdir: write\n", "runtime: lxc\n"} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		writeFile(t, path, body)
		if _, err := Load(path); err == nil {
			t.Errorf("Load(%q) error = nil, want error", body)
		}
	}
}

func TestLoad_runtimeがappleなら未対応と次にやることを伝える(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "runtime: apple\n")
	_, err := Load(path)
	want := `unsupported runtime "apple": use podman or docker (Apple container is not supported yet)`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Load() error = %v, want %q", err, want)
	}
}

func TestLoad_insecure_skip_verifyが読めて書かなければfalse(t *testing.T) {
	if Default().LLM.InsecureSkipVerify {
		t.Error("初期値で証明書を確かめない")
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "llm:\n  url: https://llm.example.com/v1\n  insecure_skip_verify: true\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.LLM.InsecureSkipVerify {
		t.Error("insecure_skip_verify: true が読めない")
	}
}

func TestLoad_insecure_skip_verifyはhttpsのURLにだけ書ける(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "llm:\n  url: http://localhost:11434/v1\n  insecure_skip_verify: true\n")
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "insecure_skip_verify") {
		t.Fatalf("Load() error = %v, want error naming insecure_skip_verify", err)
	}
}

func TestLoad_ca_fileが読めて絶対パスはそのままで書かなければ空(t *testing.T) {
	if Default().LLM.CAFile != "" {
		t.Error("初期値の llm.ca_file が空でない")
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "llm:\n  url: https://llm.example.com/v1\n  ca_file: /etc/corp/ca.pem\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.LLM.CAFile != "/etc/corp/ca.pem" {
		t.Errorf("LLM.CAFile = %q, want /etc/corp/ca.pem", cfg.LLM.CAFile)
	}
}

func TestLoad_ca_fileの相対パスは設定ファイルのフォルダからの相対(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	writeFile(t, path, "llm:\n  url: https://llm.example.com/v1\n  ca_file: certs/corp-ca.pem\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if want := filepath.Join(dir, "certs", "corp-ca.pem"); cfg.LLM.CAFile != want {
		t.Errorf("LLM.CAFile = %q, want %q", cfg.LLM.CAFile, want)
	}
}

func TestLoad_ca_fileのチルダで始まるパスは断る(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "llm:\n  url: https://llm.example.com/v1\n  ca_file: ~/certs/corp-ca.pem\n")
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "llm.ca_file") || !strings.Contains(err.Error(), "~") {
		t.Fatalf("Load() error = %v, want error naming llm.ca_file and ~", err)
	}
}

func TestLoad_ca_fileはhttpsのURLにだけ書ける(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "llm:\n  url: http://localhost:11434/v1\n  ca_file: /etc/corp/ca.pem\n")
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "llm.ca_file") || !strings.Contains(err.Error(), "https") {
		t.Fatalf("Load() error = %v, want error naming llm.ca_file and https", err)
	}
}

func TestLoad_ca_fileとinsecure_skip_verifyを両方書いたら誤り(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "llm:\n  url: https://llm.example.com/v1\n  ca_file: /etc/corp/ca.pem\n  insecure_skip_verify: true\n")
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "llm.ca_file") || !strings.Contains(err.Error(), "llm.insecure_skip_verify") {
		t.Fatalf("Load() error = %v, want error naming both fields", err)
	}
	// false と書いてあるだけなら誤りではない
	writeFile(t, path, "llm:\n  url: https://llm.example.com/v1\n  ca_file: /etc/corp/ca.pem\n  insecure_skip_verify: false\n")
	if _, err := Load(path); err != nil {
		t.Errorf("insecure_skip_verify: false と ca_file: Load() error = %v", err)
	}
}
