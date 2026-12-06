package doctor

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// sample は、指示書の出力の例と同じ結果。
var sample = Report{Checks: []Check{
	{ID: "config", Status: OK, Detail: "~/.config/moatly/config.yaml (not found; using defaults)"},
	{ID: "runtime", Status: OK, Detail: "podman 6.2.0 (/opt/podman/bin/podman)"},
	{ID: "machine", Status: OK, Detail: "podman machine running (rootful)"},
	{ID: "llm", Status: OK, Detail: "http://localhost:11434 (Ollama)"},
	{ID: "model", Status: Fail, Detail: "qwen3-coder:30b is not in Ollama", Fix: "ollama pull qwen3-coder:30b", Note: "large download", NeedsHuman: true},
	{ID: "api_key", Status: Skip, Detail: "not needed (local Ollama)"},
	{ID: "profiles", Status: OK, Detail: "redhat (1 destination, 2 tools)"},
	{ID: "images", Status: Skip, Detail: "not built yet (built on the first run; needs the internet)"},
}}

func TestWriteText_印と名前と詳細とfixと最後の行(t *testing.T) {
	var b strings.Builder
	WriteText(&b, sample)
	want := `  ✓ config    ~/.config/moatly/config.yaml (not found; using defaults)
  ✓ runtime   podman 6.2.0 (/opt/podman/bin/podman)
  ✓ machine   podman machine running (rootful)
  ✓ llm       http://localhost:11434 (Ollama)
  ✗ model     qwen3-coder:30b is not in Ollama
              fix: ollama pull qwen3-coder:30b  (large download; ask the user first)
  - api key   not needed (local Ollama)
  ✓ profiles  redhat (1 destination, 2 tools)
  - images    not built yet (built on the first run; needs the internet)
1 problem found.
`
	if b.String() != want {
		t.Errorf("WriteText =\n%s\nwant\n%s", b.String(), want)
	}
}

func TestWriteText_問題が無ければNo_problems_found(t *testing.T) {
	var b strings.Builder
	WriteText(&b, Report{Checks: []Check{{ID: "config", Status: OK, Detail: "x"}}})
	if !strings.HasSuffix(b.String(), "\nNo problems found.\n") {
		t.Errorf("WriteText = %q", b.String())
	}
}

func TestWriteJSON_okとchecksの形(t *testing.T) {
	var b strings.Builder
	if err := WriteJSON(&b, Report{Checks: sample.Checks[3:6]}); err != nil {
		t.Fatal(err)
	}
	want := `{"ok":false,"checks":[` +
		`{"id":"llm","status":"ok","detail":"http://localhost:11434 (Ollama)","fix":"","needs_human":false},` +
		`{"id":"model","status":"fail","detail":"qwen3-coder:30b is not in Ollama","fix":"ollama pull qwen3-coder:30b (large download)","needs_human":true},` +
		`{"id":"api_key","status":"skip","detail":"not needed (local Ollama)","fix":"","needs_human":false}]}`
	var got, exp any
	if err := json.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatalf("JSON でない: %v\n%s", err, b.String())
	}
	_ = json.Unmarshal([]byte(want), &exp)
	if !reflect.DeepEqual(got, exp) {
		t.Errorf("WriteJSON =\n%s\nwant\n%s", b.String(), want)
	}
}
