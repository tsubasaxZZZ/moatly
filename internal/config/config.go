// Package config は、ユーザーの設定ファイルとプロファイルを読み、
// コマンドの引数と合わせて実際に使う設定を決める。
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"
)

// Config は設定ファイル（~/.config/moatly/config.yaml）の中身。
type Config struct {
	Workdir  string   `yaml:"workdir"`
	Runtime  string   `yaml:"runtime"`
	Agent    string   `yaml:"agent"`
	Profiles []string `yaml:"profiles"`
	LLM      LLM      `yaml:"llm"`
	// MCP は、どの起動でも使う外の MCP のサーバー（名前 → URL）。moatly mcp add が書く
	MCP map[string]MCPServer `yaml:"mcp,omitempty"`
}

// LLM は、エージェントがつなぐ OpenAI 互換の API。
type LLM struct {
	URL            string `yaml:"url"`
	Model          string `yaml:"model"`
	Context        int    `yaml:"context"`
	RemoteApproved string `yaml:"remote_approved"`
}

// Default は、設定ファイルがないときの初期値。どこにも出ず、作業フォルダは読み取り専用。
func Default() Config {
	return Config{
		Workdir: "ro",
		Runtime: "auto",
		Agent:   "goose",
		LLM: LLM{
			URL:     "http://localhost:11434/v1",
			Model:   "qwen3-coder:30b",
			Context: 32768,
		},
	}
}

// Load は設定ファイルを読む。ファイルがなければ初期値を返す。書いていない値は初期値のまま。
func Load(path string) (Config, error) {
	cfg := Default()
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return Config{}, err
	}
	defer f.Close()
	if err := decodeStrict(f, &cfg); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// decodeStrict は YAML を読む。知らないフィールドはエラーにする（綴りの間違いで安全側の設定が効いていない、を防ぐ）。
// 空のファイルは何も書いていないものとして扱う。
func decodeStrict(r io.Reader, v any) error {
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// Path は設定ファイルの場所を決める。
func Path(getenv func(string) string, home string) (string, error) {
	if p := getenv("MOATLY_CONFIG"); p != "" {
		if !filepath.IsAbs(p) {
			// 相対パスだと作業フォルダの中の設定を読んでしまう。データに仕込まれた設定で柵を広げさせない
			return "", fmt.Errorf("MOATLY_CONFIG must be an absolute path: %q", p)
		}
		return p, nil
	}
	base := getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) {
		// XDG の決まりでは、相対パスは無視する
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "moatly", "config.yaml"), nil
}

// validate は値が知っているものかを確かめる。
func (c Config) validate() error {
	if !slices.Contains([]string{"ro", "rw"}, c.Workdir) {
		return fmt.Errorf("workdir must be ro or rw: %q", c.Workdir)
	}
	if !slices.Contains([]string{"auto", "podman", "docker"}, c.Runtime) {
		return fmt.Errorf("unsupported runtime %q: use podman or docker (Apple container is not supported yet)", c.Runtime)
	}
	if c.LLM.Context < 1 {
		return fmt.Errorf("llm.context must be a positive integer: %d", c.LLM.Context)
	}
	return validateMCP(c.MCP)
}
