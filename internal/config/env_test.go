package config

// テストリスト（ApplyEnv: 環境変数での上書き）
//   [x] MOATLY_LLM_URL・MOATLY_LLM_MODEL・MOATLY_LLM_CONTEXT・MOATLY_RUNTIME・MOATLY_AGENT で上書きできる
//   [-] 空の環境変数は上書きしない（実装が最初から満たすので、テストは書かない）
//   [x] 値が正しくなければエラー（MOATLY_RUNTIME=lxc、MOATLY_LLM_CONTEXT=abc）
//   [-] 柵を広げる値（profiles・workdir・remote_approved・llm.insecure_skip_verify）は環境変数では変わらない
//       （ApplyEnv がそもそも読まないので最初から通る。テストは書かず、ApplyEnv のコメントに残す）

import (
	"reflect"
	"testing"
)

func TestApplyEnv_環境変数でLLMとruntimeとagentを上書きできる(t *testing.T) {
	got, err := ApplyEnv(Default(), envOf(map[string]string{
		"MOATLY_LLM_URL":     "http://127.0.0.1:8080/v1",
		"MOATLY_LLM_MODEL":   "m",
		"MOATLY_LLM_CONTEXT": "8192",
		"MOATLY_RUNTIME":     "docker",
		"MOATLY_AGENT":       "opencode",
	}))
	if err != nil {
		t.Fatalf("ApplyEnv() error = %v", err)
	}
	want := Default()
	want.LLM.URL = "http://127.0.0.1:8080/v1"
	want.LLM.Model = "m"
	want.LLM.Context = 8192
	want.Runtime = "docker"
	want.Agent = "opencode"
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ApplyEnv() = %+v, want %+v", got, want)
	}
}

func TestApplyEnv_値が正しくなければエラー(t *testing.T) {
	for _, env := range []map[string]string{
		{"MOATLY_RUNTIME": "lxc"},
		{"MOATLY_LLM_CONTEXT": "abc"},
		{"MOATLY_LLM_CONTEXT": "0"},
	} {
		if _, err := ApplyEnv(Default(), envOf(env)); err == nil {
			t.Errorf("ApplyEnv(%v) error = nil, want error", env)
		}
	}
}
