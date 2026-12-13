package config

// テストリスト（moatly config のための、効いている値と出どころ）
//   [x] 設定ファイルも環境変数もなければ、どれも初期値で、出どころは default
//   [x] 設定ファイルに書いた値は、出どころが設定ファイルのパス（初期値と同じ値でも）
//   [x] llm.insecure_skip_verify も出す（true / false。設定ファイルにだけ書ける）
//   [x] llm.ca_file も出す（絶対パスにしたもの。書かなければ空。設定ファイルにだけ書ける）
//   [x] 環境変数で上書きした値は、出どころが環境変数の名前（設定ファイルより先）
//   [x] otel: のある設定ファイルも読める（otel は値の一覧に出さない。moatly config が別の節に出す）
//   - profiles はカンマで並べる。空なら値は空（strings.Join のまま。最初から通るので書かない）
//   - 設定ファイルや環境変数が正しくなければエラー（Load・ApplyEnv のエラーをそのまま返す。最初から通るので書かない）
//   - 何も書き換えない（読むだけ。書く処理を呼んでいないので、テストは書かない）

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func noEnv(string) string { return "" }

func TestEffective_何もなければどれも初期値で出どころはdefault(t *testing.T) {
	got, err := Effective(filepath.Join(t.TempDir(), "config.yaml"), noEnv)
	if err != nil {
		t.Fatal(err)
	}
	want := []Value{
		{"llm.url", "http://localhost:11434/v1", "default"},
		{"llm.model", "qwen3-coder:30b", "default"},
		{"llm.context", "32768", "default"},
		{"runtime", "auto", "default"},
		{"agent", "goose", "default"},
		{"workdir", "ro", "default"},
		{"profiles", "", "default"},
		{"remote_approved", "", "default"},
		{"llm.ca_file", "", "default"},
		{"llm.insecure_skip_verify", "false", "default"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Effective =\n%v\nwant\n%v", got, want)
	}
}

// writeConfig は、一時のフォルダに設定ファイルを書き、そのパスを返す。
func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// find は、名前で値を探す。
func find(t *testing.T, vs []Value, name string) Value {
	t.Helper()
	for _, v := range vs {
		if v.Name == name {
			return v
		}
	}
	t.Fatalf("%s がない: %v", name, vs)
	return Value{}
}

func TestEffective_設定ファイルに書いた値は出どころが設定ファイルのパス(t *testing.T) {
	p := writeConfig(t, "llm:\n  model: llama3\n  context: 32768\nworkdir: rw\n")
	got, err := Effective(p, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Value{
		{"llm.model", "llama3", p},
		{"llm.context", "32768", p}, // 初期値と同じ値でも、書いてあれば設定ファイル
		{"workdir", "rw", p},
		{"llm.url", "http://localhost:11434/v1", "default"},
	} {
		if v := find(t, got, want.Name); v != want {
			t.Errorf("%s = %+v, want %+v", want.Name, v, want)
		}
	}
}

func TestEffective_環境変数で上書きした値は出どころが環境変数の名前(t *testing.T) {
	p := writeConfig(t, "llm:\n  model: llama3\nruntime: docker\n")
	env := map[string]string{
		"MOATLY_LLM_URL":     "http://127.0.0.1:8000/v1",
		"MOATLY_LLM_MODEL":   "qwen3-coder:30b",
		"MOATLY_LLM_CONTEXT": "65536",
		"MOATLY_RUNTIME":     "podman",
		"MOATLY_AGENT":       "mine",
	}
	got, err := Effective(p, func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Value{
		{"llm.url", "http://127.0.0.1:8000/v1", "MOATLY_LLM_URL"},
		{"llm.model", "qwen3-coder:30b", "MOATLY_LLM_MODEL"},
		{"llm.context", "65536", "MOATLY_LLM_CONTEXT"},
		{"runtime", "podman", "MOATLY_RUNTIME"},
		{"agent", "mine", "MOATLY_AGENT"},
	} {
		if v := find(t, got, want.Name); v != want {
			t.Errorf("%s = %+v, want %+v", want.Name, v, want)
		}
	}
}

func TestEffective_insecure_skip_verifyは設定ファイルに書けば出どころが設定ファイル(t *testing.T) {
	p := writeConfig(t, "llm:\n  url: https://llm.example.com/v1\n  insecure_skip_verify: true\n")
	got, err := Effective(p, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	want := Value{"llm.insecure_skip_verify", "true", p}
	if v := find(t, got, want.Name); v != want {
		t.Errorf("%s = %+v, want %+v", want.Name, v, want)
	}
}

func TestEffective_ca_fileは絶対パスにして出し出どころは設定ファイル(t *testing.T) {
	p := writeConfig(t, "llm:\n  url: https://llm.example.com/v1\n  ca_file: corp-ca.pem\n")
	got, err := Effective(p, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	want := Value{"llm.ca_file", filepath.Join(filepath.Dir(p), "corp-ca.pem"), p}
	if v := find(t, got, want.Name); v != want {
		t.Errorf("%s = %+v, want %+v", want.Name, v, want)
	}
}

func TestEffective_otelのある設定ファイルも読める(t *testing.T) {
	p := writeConfig(t, "otel:\n  endpoint: http://localhost:4318\n  capture_content: true\n")
	if _, err := Effective(p, noEnv); err != nil {
		t.Fatal(err)
	}
}
