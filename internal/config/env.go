package config

import (
	"fmt"
	"strconv"
)

// ApplyEnv は環境変数で設定を上書きする。
// 上書きできるのは、柵を広げない値（LLM の宛先・モデル・コンテキスト長、ランタイム、エージェント）だけ。
// profiles・workdir・remote_approved・llm.insecure_skip_verify・llm.ca_file は環境変数では変えられない（ユーザーの設定ファイルと引数でだけ変える）。
// 外の LLM の宛先を環境変数で指しても、設定ファイルの remote_approved と一致しなければ使えない。
func ApplyEnv(cfg Config, getenv func(string) string) (Config, error) {
	for _, s := range []struct {
		name string
		dst  *string
	}{
		{"MOATLY_LLM_URL", &cfg.LLM.URL},
		{"MOATLY_LLM_MODEL", &cfg.LLM.Model},
		{"MOATLY_RUNTIME", &cfg.Runtime},
		{"MOATLY_AGENT", &cfg.Agent},
	} {
		if v := getenv(s.name); v != "" {
			*s.dst = v
		}
	}
	if v := getenv("MOATLY_LLM_CONTEXT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("MOATLY_LLM_CONTEXT must be an integer: %q", v)
		}
		cfg.LLM.Context = n
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}
