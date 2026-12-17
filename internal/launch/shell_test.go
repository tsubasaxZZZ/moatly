package launch

// テストリスト（--shell は LLM もモデルも使わないので、LLM が無くても起動する）
//   [x] 起動の前の確かめに、--shell かどうかを渡す（--shell のときの判定は doctor と cmd/moatly）
//   [x] --shell なら、LLM に届かなくても止めずに、警告を標準エラーに出してシェルを起動する
//   [x] --shell でなければ、LLM に届かないと今まで通り止める（launch_test.go の TestRun_LLMに届かなければ…）

import (
	"errors"
	"strings"
	"testing"
)

func TestRun_起動の前の確かめにshellかどうかを渡す(t *testing.T) {
	h := newTestHost(t)
	var got []bool
	host := h.host()
	host.Preflight = func(shell bool) error { got = append(got, shell); return nil }
	if err := Run(Options{Shell: true}, host); err != nil {
		t.Fatal(err)
	}
	if err := Run(Options{}, host); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != true || got[1] != false {
		t.Errorf("Preflight の引数 = %v, want [true false]", got)
	}
}

func TestRun_shellならLLMに届かなくても警告を出してシェルを起動する(t *testing.T) {
	h := newTestHost(t)
	h.ollama, h.ollamaErr = false, errors.New("connection refused")
	err := h.run(Options{Shell: true, HasCommand: true, ShellCommand: "true"})
	if err != nil {
		t.Fatalf("Run = %v, want nil", err)
	}
	if h.execArgs == nil {
		t.Errorf("シェルを起動しなかった")
	}
	want := "moatly: cannot reach http://localhost:11434"
	if !strings.Contains(h.stderr.String(), want) {
		t.Errorf("stderr = %q, want %q", h.stderr.String(), want)
	}
}
