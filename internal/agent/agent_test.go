package agent

// テストリスト（エージェントの定義を読み、LLM の設定を当てはめて起動に要るものを組み立てる）
//   [x] 組み込みの goose の定義を名前で取り出せる
//   [x] ollama のとき、goose の設定が Ollama を向き、文脈の長さが入る
//   [x] openai のとき、goose の設定が OpenAI 互換の中継を向き、環境変数にダミーのキーが入る
//   [x] goose の拡張機能は builtin の developer だけ（MCP が無いとき）
//   [x] MCP があれば、goose の拡張機能に streamable_http で、中継の URI と空の headers を書く
//   [x] 組み込みの goose は会話の履歴の場所を state に持つ
//   [x] 自作の定義のフォルダから定義を読める
//   [x] 知らないフィールド（network, mounts, privileged など。入れ子の中も）がある定義はエラー
//   [x] config.path・state のパスは、絶対パスで /home/agent/ の下でなければエラー
//   [x] command が空ならエラー
//   [x] 名前が見つからないときは、使える名前の一覧を含むエラー
//   [x] 名前にパスの区切りを含むとエラー（自作のフォルダの外やサブフォルダを読ませない）
//   [x] 知らない Mode なら Build はエラー
//   [x] config.path があって template がない定義はエラー
//   [-] env の値に $HOME などを書いても、ホストの環境変数は展開されない
//       → 書かなかった。実装が os.ExpandEnv などを呼ばず最初から通るため（Red にできない）

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func Test組み込みのgooseの定義を名前で取り出せる(t *testing.T) {
	d, err := Load("", "goose")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if d.Name != "goose" {
		t.Errorf("Name = %q, want goose", d.Name)
	}
	if len(d.Command) != 2 || d.Command[0] != "goose" || d.Command[1] != "session" {
		t.Errorf("Command = %v, want [goose session]", d.Command)
	}
}

// gooseの設定を組み立て、config.yaml を map として読む。
func buildGoose(t *testing.T, llm LLM) (Launch, map[string]any) {
	t.Helper()
	d, err := Load("", "goose")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	l, err := d.Build(llm)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(l.Config.Content, &cfg); err != nil {
		t.Fatalf("config.yaml が YAML として読めない: %v\n%s", err, l.Config.Content)
	}
	return l, cfg
}

func Test_ollamaのときgooseの設定がOllamaを向き文脈の長さが入る(t *testing.T) {
	l, cfg := buildGoose(t, LLM{Mode: ModeOllama, BaseURL: RelayURL, Model: "qwen3-coder:30b", Context: 32768})

	if l.Config.Path != "/home/agent/.config/goose/config.yaml" {
		t.Errorf("Config.Path = %q", l.Config.Path)
	}
	want := map[string]any{
		"GOOSE_PROVIDER":          "ollama",
		"OLLAMA_HOST":             "http://moatly-llm:11434",
		"GOOSE_MODEL":             "qwen3-coder:30b",
		"GOOSE_INPUT_LIMIT":       32768,
		"GOOSE_CONTEXT_LIMIT":     32768,
		"GOOSE_MODE":              "auto",
		"GOOSE_TELEMETRY_ENABLED": false,
	}
	for k, v := range want {
		if cfg[k] != v {
			t.Errorf("%s = %#v, want %#v", k, cfg[k], v)
		}
	}
	if _, ok := cfg["OPENAI_HOST"]; ok {
		t.Errorf("ollama のときに OPENAI_HOST がある")
	}
	if _, ok := l.Env["OPENAI_API_KEY"]; ok {
		t.Errorf("ollama のときに OPENAI_API_KEY がある")
	}
}

func Test_openaiのときgooseの設定がOpenAI互換の中継を向き環境変数にダミーのキーが入る(t *testing.T) {
	l, cfg := buildGoose(t, LLM{Mode: ModeOpenAI, BaseURL: RelayURL, Model: "gpt-x", Context: 128000})

	want := map[string]any{
		"GOOSE_PROVIDER":      "openai",
		"OPENAI_HOST":         "http://moatly-llm:11434",
		"OPENAI_BASE_PATH":    "v1/chat/completions",
		"GOOSE_MODEL":         "gpt-x",
		"GOOSE_CONTEXT_LIMIT": 128000,
	}
	for k, v := range want {
		if cfg[k] != v {
			t.Errorf("%s = %#v, want %#v", k, cfg[k], v)
		}
	}
	if _, ok := cfg["OLLAMA_HOST"]; ok {
		t.Errorf("openai のときに OLLAMA_HOST がある")
	}
	// 本物のキーは中継のコンテナが付け替える。ここには空でないダミーが入る。
	if l.Env["OPENAI_API_KEY"] == "" {
		t.Errorf("OPENAI_API_KEY が空。goose の openai プロバイダーはキーを必須にする")
	}
}

func Test_gooseの拡張機能はbuiltinのdeveloperだけ(t *testing.T) {
	_, cfg := buildGoose(t, LLM{Mode: ModeOllama, BaseURL: RelayURL, Model: "m", Context: 8192})

	exts, ok := cfg["extensions"].(map[string]any)
	if !ok {
		t.Fatalf("extensions = %#v, want map", cfg["extensions"])
	}
	if len(exts) != 1 {
		t.Errorf("extensions の数 = %d, want 1: %#v", len(exts), exts)
	}
	dev, _ := exts["developer"].(map[string]any)
	want := map[string]any{"type": "builtin", "name": "developer", "enabled": true, "bundled": true, "timeout": 300}
	for k, v := range want {
		if dev[k] != v {
			t.Errorf("developer.%s = %#v, want %#v", k, dev[k], v)
		}
	}
}

// writeFile は一時フォルダにファイルを書く。
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func Test自作の定義のフォルダから定義を読める(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "myagent.yaml", `name: myagent
command: [myagent, run]
config:
  path: /home/agent/.myagent/config.toml
  template: myagent.toml.tmpl
state:
  - /home/agent/.myagent/history
`)
	writeFile(t, dir, "myagent.toml.tmpl", `model = "{{ .Model }}"`+"\n")

	d, err := Load(dir, "myagent")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	l, err := d.Build(LLM{Mode: ModeOllama, BaseURL: RelayURL, Model: "qwen3-coder:30b", Context: 32768})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if got := string(l.Config.Content); got != "model = \"qwen3-coder:30b\"\n" {
		t.Errorf("Config.Content = %q", got)
	}
	if len(l.Command) != 2 || l.Command[0] != "myagent" {
		t.Errorf("Command = %v", l.Command)
	}
	if len(l.State) != 1 || l.State[0] != "/home/agent/.myagent/history" {
		t.Errorf("State = %v", l.State)
	}
}

func Test知らないフィールドがある定義はエラーにする(t *testing.T) {
	// 定義から柵（ネットワーク・権限・マウント）を広げさせない
	for _, field := range []string{
		"network: host",
		"mounts: [/:/host]",
		"privileged: true",
		"config: {path: /home/agent/c, template: c.tmpl, readonly: false}", // 入れ子の中も
	} {
		t.Run(field, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "bad.yaml", "name: bad\ncommand: [bad]\n"+field+"\n")
			if _, err := Load(dir, "bad"); err == nil {
				t.Errorf("Load() error = nil, want error for %q", field)
			}
		})
	}
}

func Test_configのpathとstateのパスは絶対パスでhome_agentの下でなければエラー(t *testing.T) {
	cases := map[string]string{
		"config.path が相対パス":              "config: {path: .config/c.yaml, template: c.tmpl}",
		"config.path が /home/agent の外":   "config: {path: /etc/passwd, template: c.tmpl}",
		"config.path が .. で外に出る":         "config: {path: /home/agent/../../etc/passwd, template: c.tmpl}",
		"config.path が /home/agent そのもの": "config: {path: /home/agent, template: c.tmpl}",
		"config.path が /home/agentx の下":  "config: {path: /home/agentx/c.yaml, template: c.tmpl}",
		"state が相対パス":                    "state: [.local/share/x]",
		"state が /home/agent の外":         "state: [/work]",
		"state が .. で外に出る":               "state: [/home/agent/../../tmp]",
	}
	for name, field := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "bad.yaml", "name: bad\ncommand: [bad]\n"+field+"\n")
			writeFile(t, dir, "c.tmpl", "x: 1\n")
			if _, err := Load(dir, "bad"); err == nil {
				t.Errorf("Load() error = nil, want error for %q", field)
			}
		})
	}
}

func Test_commandが空ならエラー(t *testing.T) {
	for name, def := range map[string]string{
		"command がない":       "name: bad\n",
		"command が空の配列":     "name: bad\ncommand: []\n",
		"command の先頭が空の文字列": "name: bad\ncommand: ['', x]\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "bad.yaml", def)
			if _, err := Load(dir, "bad"); err == nil {
				t.Errorf("Load() error = nil, want error")
			}
		})
	}
}

func Test名前が見つからないときは使える名前の一覧を含むエラー(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "myagent.yaml", "name: myagent\ncommand: [myagent]\n")
	writeFile(t, dir, "notes.txt", "定義ではないファイル\n")

	_, err := Load(dir, "nosuch")
	if err == nil {
		t.Fatal("Load() error = nil, want error")
	}
	msg := err.Error()
	for _, want := range []string{"nosuch", "goose", "myagent"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q に %q が含まれない", msg, want)
		}
	}
	if strings.Contains(msg, "notes") {
		t.Errorf("error %q に定義ではないファイルの名前が含まれる", msg)
	}
}

func Test名前にパスの区切りを含むとエラー(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "sub"), "x.yaml", "name: x\ncommand: [x]\n")

	for _, name := range []string{"sub/x", "../x", ""} {
		if _, err := Load(dir, name); err == nil {
			t.Errorf("Load(%q) error = nil, want error", name)
		}
	}
}

func Test知らないModeならBuildはエラー(t *testing.T) {
	d, err := Load("", "goose")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Build(LLM{Mode: "anthropic", BaseURL: RelayURL, Model: "m", Context: 8192}); err == nil {
		t.Error("Build() error = nil, want error")
	}
}

func Test_config_pathがあってtemplateがない定義はエラー(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", "name: bad\ncommand: [bad]\nconfig: {path: /home/agent/c.yaml}\n")
	if _, err := Load(dir, "bad"); err == nil {
		t.Error("Load() error = nil, want error")
	}
}

func Test組み込みのgooseは会話の履歴の場所をstateに持つ(t *testing.T) {
	l, _ := buildGoose(t, LLM{Mode: ModeOllama, BaseURL: RelayURL, Model: "m", Context: 8192})
	want := []string{"/home/agent/.local/share/goose", "/home/agent/.local/state/goose"}
	if strings.Join(l.State, ",") != strings.Join(want, ",") {
		t.Errorf("State = %v, want %v", l.State, want)
	}
}

func Test_MCPがあればgooseの拡張機能にstreamable_httpで中継のURIを書く(t *testing.T) {
	_, cfg := buildGoose(t, LLM{Mode: ModeOllama, BaseURL: RelayURL, Model: "m", Context: 8192,
		MCP: []MCP{{Name: "docs", URI: "http://moatly-mcp-0123456789ab:11434/mcp"}, {Name: "my-tickets", URI: "http://moatly-mcp-ba9876543210:11434/"}}})
	exts, _ := cfg["extensions"].(map[string]any)
	if len(exts) != 3 || exts["developer"] == nil {
		t.Fatalf("extensions = %#v", exts)
	}
	for name, uri := range map[string]string{"docs": "http://moatly-mcp-0123456789ab:11434/mcp", "my-tickets": "http://moatly-mcp-ba9876543210:11434/"} {
		e, _ := exts[name].(map[string]any)
		want := map[string]any{"type": "streamable_http", "name": name, "enabled": true, "uri": uri, "timeout": 300}
		for k, v := range want {
			if e[k] != v {
				t.Errorf("%s.%s = %#v, want %#v", name, k, e[k], v)
			}
		}
		if h, ok := e["headers"].(map[string]any); !ok || len(h) != 0 {
			t.Errorf("%s.headers = %#v, want {}", name, e["headers"])
		}
	}
}
