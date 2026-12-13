package main

// テストリスト（役割と、環境変数の受け取り。MCP と OpenTelemetry の後ろの中継は 1 つの役割 service にまとめた）
//   [x] LLM_ROLE=service SVC_KIND=mcp は SVC_NAME・SVC_UPSTREAM・SVC_HOST_HEADER・SVC_PATH を読む（欠けていれば起動しない）。トークンは /run/secrets/mcp/token
//   [x] SVC_KIND=otel は SVC_NAME が要らず、SVC_PATH は空でもよい。認証は /run/secrets/otel/auth
//   [x] 表に無い種類・SVC_KIND が無いときは起動しない。前の版の LLM_ROLE=mcp・otel は受け付けない

import (
	"testing"
)

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func Test設定は環境変数から読む(t *testing.T) {
	cfg, err := configFromEnv(env(map[string]string{
		"LLM_MODE": "ollama", "LLM_UPSTREAM": "http://h:11434", "LLM_HOST_HEADER": "localhost:11434",
		"LLM_PREFIX": "/v1", "LLM_MODEL": "qwen3-coder:30b",
	}))
	want := Config{Mode: "ollama", Upstream: "http://h:11434", HostHeader: "localhost:11434", Prefix: "/v1", Model: "qwen3-coder:30b", KeyFile: "/run/secrets/llm/key"}
	if err != nil || cfg != want {
		t.Errorf("cfg = %+v, %v", cfg, err)
	}
}

func TestLLM_INSECURE_SKIP_VERIFYは1なら証明書を確かめず無いか0なら確かめる(t *testing.T) {
	base := map[string]string{"LLM_MODE": "openai", "LLM_UPSTREAM": "https://h", "LLM_HOST_HEADER": "h", "LLM_PREFIX": "", "LLM_MODEL": "m"}
	for v, want := range map[string]bool{"": false, "0": false, "1": true} {
		m := map[string]string{"LLM_INSECURE_SKIP_VERIFY": v}
		for k, x := range base {
			m[k] = x
		}
		cfg, err := configFromEnv(env(m))
		if err != nil || cfg.InsecureSkipVerify != want {
			t.Errorf("LLM_INSECURE_SKIP_VERIFY=%q: InsecureSkipVerify = %v, %v; want %v", v, cfg.InsecureSkipVerify, err, want)
		}
	}
	if cfg, err := configFromEnv(env(base)); err != nil || cfg.InsecureSkipVerify {
		t.Errorf("無いとき: InsecureSkipVerify = %v, %v; want false", cfg.InsecureSkipVerify, err)
	}
	// 知らない値は、どちらとも決めずに起動しない（true・yes などを確かめないつもりで書いたのに確かめる、を防ぐ）
	for _, v := range []string{"true", "yes", "2"} {
		m := map[string]string{"LLM_INSECURE_SKIP_VERIFY": v}
		for k, x := range base {
			m[k] = x
		}
		if _, err := configFromEnv(env(m)); err == nil {
			t.Errorf("LLM_INSECURE_SKIP_VERIFY=%q でも起動する", v)
		}
	}
}

func Test設定の環境変数が欠けていれば起動しない(t *testing.T) {
	full := map[string]string{"LLM_MODE": "openai", "LLM_UPSTREAM": "https://h", "LLM_HOST_HEADER": "h", "LLM_PREFIX": "", "LLM_MODEL": "m"}
	for k := range full {
		m := map[string]string{}
		for k2, v := range full {
			if k2 != k {
				m[k2] = v
			}
		}
		if _, err := configFromEnv(env(m)); err == nil {
			t.Errorf("%s が無くても起動する", k)
		}
	}
	bad := map[string]string{"LLM_MODE": "other", "LLM_UPSTREAM": "https://h", "LLM_HOST_HEADER": "h", "LLM_PREFIX": "", "LLM_MODEL": "m"}
	if _, err := configFromEnv(env(bad)); err == nil {
		t.Error("知らない LLM_MODE でも起動する")
	}
	empty := map[string]string{"LLM_MODE": "openai", "LLM_UPSTREAM": "https://h", "LLM_HOST_HEADER": "h", "LLM_PREFIX": "", "LLM_MODEL": ""}
	if _, err := configFromEnv(env(empty)); err == nil {
		t.Error("model が空でも起動する")
	}
}

func Test役割はLLM_ROLEで選び前の中継は上流の設定を要らない(t *testing.T) {
	r, err := roleFromEnv(env(map[string]string{"LLM_ROLE": "front"}))
	if err != nil || r.front != true {
		t.Errorf("front: %+v, %v", r, err)
	}
	full := map[string]string{"LLM_ROLE": "back", "LLM_MODE": "openai", "LLM_UPSTREAM": "https://h", "LLM_HOST_HEADER": "h", "LLM_PREFIX": "", "LLM_MODEL": "m"}
	r, err = roleFromEnv(env(full))
	if err != nil || r.front || r.cfg.Upstream != "https://h" {
		t.Errorf("back: %+v, %v", r, err)
	}
	if _, err := roleFromEnv(env(map[string]string{"LLM_ROLE": "back"})); err == nil {
		t.Error("後ろの中継が上流の設定なしで起動する")
	}
	for _, v := range []string{"", "other"} {
		if _, err := roleFromEnv(env(map[string]string{"LLM_ROLE": v})); err == nil {
			t.Errorf("LLM_ROLE=%q でも起動する", v)
		}
	}
	if _, err := roleFromEnv(env(map[string]string{})); err == nil {
		t.Error("LLM_ROLE が無くても起動する")
	}
}

func TestLLM_CA_FILEはCAのファイルの場所で無ければ空(t *testing.T) {
	base := map[string]string{"LLM_MODE": "openai", "LLM_UPSTREAM": "https://h", "LLM_HOST_HEADER": "h", "LLM_PREFIX": "", "LLM_MODEL": "m"}
	if cfg, err := configFromEnv(env(base)); err != nil || cfg.CAFile != "" {
		t.Errorf("無いとき: CAFile = %q, %v; want 空", cfg.CAFile, err)
	}
	base["LLM_CA_FILE"] = "/run/moatly-ca/ca.pem"
	if cfg, err := configFromEnv(env(base)); err != nil || cfg.CAFile != "/run/moatly-ca/ca.pem" {
		t.Errorf("CAFile = %q, %v; want /run/moatly-ca/ca.pem", cfg.CAFile, err)
	}
	// 確かめない設定と一緒なら、どちらとも決めずに起動しない（moatly は両方を渡さない）
	base["LLM_INSECURE_SKIP_VERIFY"] = "1"
	if _, err := configFromEnv(env(base)); err == nil {
		t.Error("LLM_CA_FILE と LLM_INSECURE_SKIP_VERIFY=1: error = nil")
	}
}

func Test役割serviceの種類mcpは名前と宛先を環境変数から読みトークンのファイルは決まった場所(t *testing.T) {
	full := map[string]string{"LLM_ROLE": "service", "SVC_KIND": "mcp", "SVC_NAME": "docs", "SVC_UPSTREAM": "https://mcp.example:443",
		"SVC_HOST_HEADER": "mcp.example", "SVC_PATH": "/mcp"}
	r, err := roleFromEnv(env(full))
	want := ServiceConfig{Kind: "mcp", Name: "docs", Upstream: "https://mcp.example:443", HostHeader: "mcp.example", Path: "/mcp", SecretFile: "/run/secrets/mcp/token"}
	if err != nil || r.front || r.svc == nil || *r.svc != want {
		t.Fatalf("service mcp: %+v, %v", r, err)
	}
	for k := range full {
		if k == "LLM_ROLE" {
			continue
		}
		m := map[string]string{}
		for k2, v := range full {
			if k2 != k {
				m[k2] = v
			}
		}
		if _, err := roleFromEnv(env(m)); err == nil {
			t.Errorf("%s が無くても起動する", k)
		}
	}
}

func Test役割serviceの種類otelは名前が要らず基点のパスは空でもよく認証のファイルは決まった場所(t *testing.T) {
	full := map[string]string{"LLM_ROLE": "service", "SVC_KIND": "otel", "SVC_UPSTREAM": "http://host.containers.internal:3000",
		"SVC_HOST_HEADER": "localhost:3000", "SVC_PATH": "/api/public/otel"}
	r, err := roleFromEnv(env(full))
	want := ServiceConfig{Kind: "otel", Upstream: "http://host.containers.internal:3000", HostHeader: "localhost:3000", Path: "/api/public/otel",
		SecretFile: "/run/secrets/otel/auth"}
	if err != nil || r.svc == nil || *r.svc != want {
		t.Fatalf("service otel: %+v, %v", r, err)
	}
	full["SVC_PATH"] = ""
	if r, err := roleFromEnv(env(full)); err != nil || r.svc.Path != "" {
		t.Errorf("空の SVC_PATH: %+v, %v", r.svc, err)
	}
	for _, k := range []string{"SVC_UPSTREAM", "SVC_HOST_HEADER", "SVC_PATH"} {
		m := map[string]string{}
		for k2, v := range full {
			if k2 != k {
				m[k2] = v
			}
		}
		if _, err := roleFromEnv(env(m)); err == nil {
			t.Errorf("%s が無くても起動する", k)
		}
	}
}

func Test役割serviceは表に無い種類なら起動せず前の版の役割mcpとotelも受け付けない(t *testing.T) {
	base := map[string]string{"LLM_ROLE": "service", "SVC_NAME": "docs", "SVC_UPSTREAM": "https://h:443", "SVC_HOST_HEADER": "h", "SVC_PATH": "/x"}
	for _, kind := range []string{"", "llm", "MCP", "otel,mcp"} {
		m := map[string]string{"SVC_KIND": kind}
		for k, v := range base {
			m[k] = v
		}
		if _, err := roleFromEnv(env(m)); err == nil {
			t.Errorf("SVC_KIND=%q でも起動する", kind)
		}
	}
	if _, err := roleFromEnv(env(base)); err == nil {
		t.Error("SVC_KIND が無くても起動する")
	}
	for _, role := range []string{"mcp", "otel"} {
		m := map[string]string{"LLM_ROLE": role, "MCP_NAME": "docs", "MCP_UPSTREAM": "https://h:443", "MCP_HOST_HEADER": "h", "MCP_PATH": "/x",
			"OTEL_UPSTREAM": "https://h:443", "OTEL_HOST_HEADER": "h", "OTEL_PATH": "", "OTEL_SIGNALS": "traces"}
		if _, err := roleFromEnv(env(m)); err == nil {
			t.Errorf("LLM_ROLE=%s でも起動する", role)
		}
	}
}
