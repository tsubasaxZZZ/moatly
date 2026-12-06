// Package agent は、エージェントの定義（YAML）を読み、LLM の設定を当てはめて、起動に要るものを組み立てる。
// 定義から柵（ネットワーク・権限・マウント）は広げられない。柵の作りは本体（internal/sandbox）が決める。
package agent

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"text/template"

	"go.yaml.in/yaml/v3"
)

//go:embed builtin
var builtinFS embed.FS

// LLM の宛先の種類。
const (
	ModeOllama = "ollama" // Ollama（Ollama 独自の API も使える）
	ModeOpenAI = "openai" // OpenAI 互換の API
)

// RelayURL は、柵の中から見た LLM の中継の宛先。
const RelayURL = "http://moatly-llm:11434"

// AgentHome はコンテナの中のエージェントのホーム。設定と状態はこの下にしか置けない。
const AgentHome = "/home/agent"

// LLM はテンプレートに渡す LLM の設定。
type LLM struct {
	Mode    string // ModeOllama か ModeOpenAI
	BaseURL string // 柵の中から見た LLM の中継の宛先（RelayURL）
	Model   string
	Context int   // 文脈の長さ（トークン）
	MCP     []MCP // 外の MCP のサーバー（中継を通す。名前の順）
}

// MCP は、テンプレートに渡す外の MCP のサーバー 1 つ。URI は柵の中から見た中継の宛先（トークンは含まない）。
type MCP struct {
	Name string
	URI  string
}

// Definition はエージェントの定義。
type Definition struct {
	Name    string     `yaml:"name"`
	Command []string   `yaml:"command"`
	Config  ConfigSpec `yaml:"config"`
	// Env はエージェントに渡す環境変数。秘密は書かない。値はテンプレートで LLM の値を使える
	Env map[string]string `yaml:"env"`
	// State は会話の履歴など、書き込みが要るコンテナの中の場所（SessionDir の下にマウントされる）
	State []string `yaml:"state"`

	fsys fs.FS // テンプレートを探す場所
}

// ConfigSpec は、moatly が起動のたびに作る設定のファイルの指定。
type ConfigSpec struct {
	Path     string `yaml:"path"`     // コンテナの中のパス
	Template string `yaml:"template"` // 定義と同じ場所にあるテンプレートのファイル名
}

// Launch は起動に要るもの。
type Launch struct {
	Command []string
	Env     map[string]string
	Config  ConfigFile
	State   []string // 書き込みが要るコンテナの中の場所
}

// ConfigFile は、作った設定のファイル。
type ConfigFile struct {
	Path    string
	Content []byte
}

// Load は名前でエージェントの定義を読む。
// userDir（例 ~/.config/moatly/agents）にあればそれを、なければ組み込みの定義を使う。
// userDir が空なら組み込みの定義だけを探す。
func Load(userDir, name string) (Definition, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return Definition{}, fmt.Errorf("invalid agent name %q", name)
	}
	for _, fsys := range sources(userDir) {
		data, err := fs.ReadFile(fsys, name+".yaml")
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Definition{}, err
		}
		d, err := parse(data)
		if err != nil {
			return Definition{}, err
		}
		d.fsys = fsys
		return d, nil
	}
	return Definition{}, fmt.Errorf("agent %q not found (available: %s)", name, strings.Join(Names(userDir), ", "))
}

// Names は使えるエージェントの名前の一覧（重複なし・名前の順）。
func Names(userDir string) []string {
	seen := map[string]bool{}
	for _, fsys := range sources(userDir) {
		matches, _ := fs.Glob(fsys, "*.yaml") // パターンは正しいので失敗しない。フォルダがなければ空
		for _, m := range matches {
			seen[strings.TrimSuffix(m, ".yaml")] = true
		}
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// sources は定義を探す場所。先にあるものが優先。
func sources(userDir string) []fs.FS {
	var list []fs.FS
	if userDir != "" {
		list = append(list, os.DirFS(userDir))
	}
	builtin, _ := fs.Sub(builtinFS, "builtin") // "builtin" は埋め込み済みなので失敗しない
	return append(list, builtin)
}

func parse(data []byte) (Definition, error) {
	var d Definition
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // 知らないフィールドで柵を広げようとする定義を拒む
	if err := dec.Decode(&d); err != nil {
		return Definition{}, fmt.Errorf("parse agent definition: %w", err)
	}
	if err := d.validate(); err != nil {
		return Definition{}, fmt.Errorf("agent %s: %w", d.Name, err)
	}
	return d, nil
}

// validate は定義が柵の内側に収まっているかを確かめる。
func (d Definition) validate() error {
	if len(d.Command) == 0 || d.Command[0] == "" {
		return errors.New("command must not be empty")
	}
	if d.Config.Path != "" || d.Config.Template != "" {
		if err := underAgentHome(d.Config.Path); err != nil {
			return fmt.Errorf("config.path: %w", err)
		}
		if d.Config.Template == "" {
			return errors.New("config.template must be set with config.path")
		}
	}
	for _, p := range d.State {
		if err := underAgentHome(p); err != nil {
			return fmt.Errorf("state: %w", err)
		}
	}
	return nil
}

// underAgentHome は、p が絶対パスで AgentHome の下（AgentHome そのものは含まない）かを確かめる。
func underAgentHome(p string) error {
	if !path.IsAbs(p) || path.Clean(p) != p || !strings.HasPrefix(p, AgentHome+"/") {
		return fmt.Errorf("%q must be a clean absolute path under %s/", p, AgentHome)
	}
	return nil
}

// Build は LLM の設定を当てはめて、起動に要るものを組み立てる。
func (d Definition) Build(llm LLM) (Launch, error) {
	if llm.Mode != ModeOllama && llm.Mode != ModeOpenAI {
		return Launch{}, fmt.Errorf("unknown LLM mode %q (want %s or %s)", llm.Mode, ModeOllama, ModeOpenAI)
	}
	l := Launch{Command: d.Command, Env: map[string]string{}, State: d.State}
	if d.Config.Path != "" {
		text, err := fs.ReadFile(d.fsys, d.Config.Template)
		if err != nil {
			return Launch{}, fmt.Errorf("agent %s: config template: %w", d.Name, err)
		}
		content, err := render(d.Config.Template, string(text), llm)
		if err != nil {
			return Launch{}, fmt.Errorf("agent %s: config template: %w", d.Name, err)
		}
		l.Config = ConfigFile{Path: d.Config.Path, Content: []byte(content)}
	}
	for k, v := range d.Env {
		s, err := render(k, v, llm)
		if err != nil {
			return Launch{}, fmt.Errorf("agent %s: env %s: %w", d.Name, k, err)
		}
		if s != "" {
			l.Env[k] = s
		}
	}
	return l, nil
}

// render は文字列のテンプレートに LLM の設定を当てはめる。
func render(name, text string, llm LLM) (string, error) {
	tmpl, err := template.New(name).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, llm); err != nil {
		return "", err
	}
	return buf.String(), nil
}
