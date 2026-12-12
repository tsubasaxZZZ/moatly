package config

import (
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// Value は、効いている設定の値と、その出どころ。
type Value struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Source string `json:"source"` // default・設定ファイルのパス・環境変数の名前
}

// SourceDefault は、初期値のままの値の出どころ。
const SourceDefault = "default"

// written は、設定ファイルに書いてある項目（書いていなければ nil）。
type written struct {
	Workdir  *string   `yaml:"workdir"`
	Runtime  *string   `yaml:"runtime"`
	Agent    *string   `yaml:"agent"`
	Profiles *[]string `yaml:"profiles"`
	LLM      struct {
		URL                *string `yaml:"url"`
		Model              *string `yaml:"model"`
		Context            *int    `yaml:"context"`
		RemoteApproved     *string `yaml:"remote_approved"`
		InsecureSkipVerify *bool   `yaml:"insecure_skip_verify"`
		CAFile             *string `yaml:"ca_file"`
	} `yaml:"llm"`
	MCP  map[string]MCPServer `yaml:"mcp"`  // MCP は値の一覧に出さない（moatly config が別に出す）
	OTel OTel                 `yaml:"otel"` // otel も値の一覧に出さない（moatly config が別の節に出す）
}

// Effective は、設定ファイル（path）と環境変数から、効いている値と出どころを返す。何も書き換えない。
func Effective(path string, getenv func(string) string) ([]Value, error) {
	cfg, err := Load(path)
	if err == nil {
		cfg, err = ApplyEnv(cfg, getenv)
	}
	if err != nil {
		return nil, err
	}
	var w written
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		// Load で読めたファイルなので、ここでは失敗しない
		if err := decodeStrict(f, &w); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	// from は出どころ。環境変数（env。上書きできない項目は空）が先、次に設定ファイル
	from := func(set bool, env string) string {
		if env != "" && getenv(env) != "" {
			return env
		}
		if set {
			return path
		}
		return SourceDefault
	}
	return []Value{
		{"llm.url", cfg.LLM.URL, from(w.LLM.URL != nil, "MOATLY_LLM_URL")},
		{"llm.model", cfg.LLM.Model, from(w.LLM.Model != nil, "MOATLY_LLM_MODEL")},
		{"llm.context", strconv.Itoa(cfg.LLM.Context), from(w.LLM.Context != nil, "MOATLY_LLM_CONTEXT")},
		{"runtime", cfg.Runtime, from(w.Runtime != nil, "MOATLY_RUNTIME")},
		{"agent", cfg.Agent, from(w.Agent != nil, "MOATLY_AGENT")},
		{"workdir", cfg.Workdir, from(w.Workdir != nil, "")},
		{"profiles", strings.Join(cfg.Profiles, ", "), from(w.Profiles != nil, "")},
		{"remote_approved", cfg.LLM.RemoteApproved, from(w.LLM.RemoteApproved != nil, "")},
		{"llm.ca_file", cfg.LLM.CAFile, from(w.LLM.CAFile != nil, "")},
		{"llm.insecure_skip_verify", strconv.FormatBool(cfg.LLM.InsecureSkipVerify), from(w.LLM.InsecureSkipVerify != nil, "")},
	}, nil
}
