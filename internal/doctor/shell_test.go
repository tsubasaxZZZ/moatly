package doctor

// テストリスト（moatly --shell の起動の前の確かめ: シェルは LLM を使わない）
//   [x] ShellOK: runtime・machine に問題が無ければ true（llm・model・api_key の問題は数えない）
//   [x] ShellOK: runtime に問題があれば false
//   [x] ShellOK: machine に問題があれば false
//   [x] WriteShellWarnings: ✗ の項目を doctor と同じ形で書き、最後に、それでもシェルを起動する 1 行

import (
	"strings"
	"testing"
)

func TestShellOK_llmとmodelとapi_keyの問題は数えない(t *testing.T) {
	r := Report{Checks: []Check{
		{ID: "runtime", Status: OK},
		{ID: "machine", Status: OK},
		{ID: "llm", Status: Fail},
		{ID: "model", Status: Fail},
		{ID: "api_key", Status: Fail},
	}}
	if !r.ShellOK() {
		t.Errorf("ShellOK = false, want true")
	}
}

func TestShellOK_runtimeに問題があればfalse(t *testing.T) {
	r := Report{Checks: []Check{
		{ID: "runtime", Status: Fail},
		{ID: "machine", Status: OK},
	}}
	if r.ShellOK() {
		t.Errorf("ShellOK = true, want false")
	}
}

func TestShellOK_machineに問題があればfalse(t *testing.T) {
	r := Report{Checks: []Check{
		{ID: "runtime", Status: OK},
		{ID: "machine", Status: Fail},
	}}
	if r.ShellOK() {
		t.Errorf("ShellOK = true, want false")
	}
}

func TestWriteShellWarnings_failの項目と最後にそれでもシェルを起動する1行(t *testing.T) {
	var b strings.Builder
	WriteShellWarnings(&b, Report{Checks: sample.Checks[1:6]})
	want := `  ✗ model     qwen3-coder:30b is not in Ollama
              fix: ollama pull qwen3-coder:30b  (large download; ask the user first)
moatly starts the shell anyway: the shell does not use the LLM. Fix these before you run the agent.
`
	if b.String() != want {
		t.Errorf("WriteShellWarnings =\n%s\nwant\n%s", b.String(), want)
	}
}
