package doctor

// テストリスト（起動の前の確かめ: moatly と moatly --shell が最初に流す）
//   [x] Preflight は runtime・machine・llm・model・api_key の 5 つだけを、この順で返す（config・profiles・images は流さない）
//   [x] Preflight でも、設定ファイルの LLM の URL とモデルで確かめる（config の項目は出さないが、読む）
//   [x] machine が無ければ、fix は podman machine init --rootful（podman machine start ではない。checkMachine をそのまま使うので最初から通った。前の起動の案内に戻らないための見張り）
//   [x] WriteNotStarted: ✗ の項目だけを doctor と同じ形で書き、最後に "moatly did not start. ..." の 1 行
//   [x] WriteNotStarted: ✓ と - は書かない

import (
	"strings"
	"testing"
)

func TestPreflight_runtimeとmachineとllmとmodelとapi_keyの5つだけを返す(t *testing.T) {
	w := newWorld(t)
	var ids []string
	for _, c := range Preflight(w.host()).Checks {
		ids = append(ids, c.ID)
	}
	if got, want := strings.Join(ids, " "), "runtime machine llm model api_key"; got != want {
		t.Errorf("ids = %q, want %q", got, want)
	}
}

func TestPreflight_設定ファイルと環境変数のモデルで確かめる(t *testing.T) {
	w := newWorld(t)
	w.writeConfig(t, "llm:\n  model: llama3:8b\n")
	c := check(t, Preflight(w.host()), "model")
	if c.Status != Fail || c.Detail != "llama3:8b is not in Ollama" {
		t.Errorf("設定ファイル: model = %+v", c)
	}
	w.env["MOATLY_LLM_MODEL"] = "nosuch-model:1b"
	c = check(t, Preflight(w.host()), "model")
	if c.Status != Fail || c.Fix != "ollama pull nosuch-model:1b" {
		t.Errorf("環境変数: model = %+v", c)
	}
}

func TestPreflight_machineが無ければfixはmachine_init_rootful(t *testing.T) {
	w := newWorld(t)
	delete(w.eng.replies, "machine inspect")
	delete(w.eng.replies, "version --format") // machine が無ければ podman にもつながらない
	c := check(t, Preflight(w.host()), "machine")
	if c.Status != Fail || c.Fix != "podman machine init --rootful && podman machine start" {
		t.Errorf("machine = %+v", c)
	}
	if r := check(t, Preflight(w.host()), "runtime"); r.Status != OK {
		t.Errorf("runtime = %+v（machine の fix より先に podman machine start の案内を出さない）", r)
	}
}

func TestWriteNotStarted_failの項目だけをdoctorと同じ形で書き最後に1行(t *testing.T) {
	var b strings.Builder
	WriteNotStarted(&b, Report{Checks: sample.Checks[1:6]})
	want := `  ✗ model     qwen3-coder:30b is not in Ollama
              fix: ollama pull qwen3-coder:30b  (large download; ask the user first)
moatly did not start. Run "moatly doctor" for the full check.
`
	if b.String() != want {
		t.Errorf("WriteNotStarted =\n%s\nwant\n%s", b.String(), want)
	}
}
