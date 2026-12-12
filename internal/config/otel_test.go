package config

// テストリスト（OpenTelemetry の送り先: 設定ファイルの otel:）
//   [x] otel: が無ければ Resolve の OTel は nil（何も起動しない）
//   [x] otel.endpoint を読み、Resolve が分解した宛先と既定（signals は traces だけ・capture_content は false）を持つ
//   [x] endpoint は http(s)。ユーザー名・問い合わせ・# は不可（llm.url・MCP と同じ）
//   [x] このマシンの外の endpoint は https だけ
//   [x] endpoint の末尾の / は除く（goose が /v1/traces を足す）
//   [x] endpoint が空なのにほかの項目があればエラー（効かない設定を黙って受け入れない）
//   [x] signals は traces・metrics・logs だけ。重複・空の一覧はエラー
//   [x] headers の名前はトークンの形だけ。値に改行などの制御文字は不可
//   [x] headers に認証のヘッダー（Authorization・Proxy-Authorization・Cookie・X-Api-Key など）を書いたらエラー（moatly login otel を案内）
//   [x] headers に中継が決めるヘッダー（Host・Content-Type・Content-Length など）を書いたらエラー
//   - プロファイルには otel: を書けない（Profile に項目が無く、知らない項目のエラーになる。最初から通るので書かない）
//   - 環境変数では変えられない（ApplyEnv は otel に触らない。最初から通るので書かない）

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// loadOTel は、設定ファイルの中身 yaml を読み、Resolve した結果を返す。
func loadOTel(t *testing.T, yaml string) (Resolved, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		return Resolved{}, err
	}
	return Resolve(cfg, Flags{}, fakeProfiles{})
}

func TestResolve_otelが無ければOTelはnil(t *testing.T) {
	r, err := loadOTel(t, "workdir: ro\n")
	if err != nil {
		t.Fatal(err)
	}
	if r.OTel != nil {
		t.Errorf("OTel = %+v, want nil", r.OTel)
	}
}

func TestResolve_otelのendpointを分解し既定を持つ(t *testing.T) {
	r, err := loadOTel(t, "otel:\n  endpoint: http://localhost:3000/api/public/otel\n")
	if err != nil {
		t.Fatal(err)
	}
	if r.OTel == nil {
		t.Fatal("OTel = nil")
	}
	want := ResolvedOTel{
		URL:      "http://localhost:3000/api/public/otel",
		Endpoint: Endpoint{Scheme: "http", Host: "localhost", Port: 3000, Path: "/api/public/otel", Local: true},
		Signals:  []string{"traces"},
	}
	if !reflect.DeepEqual(*r.OTel, want) {
		t.Errorf("OTel = %+v, want %+v", *r.OTel, want)
	}
}

// otelErr は、otel: に body（インデント済みの行）を書いた設定を読み、エラーを返す（読めれば nil）。
func otelErr(t *testing.T, body string) error {
	t.Helper()
	_, err := loadOTel(t, "otel:\n"+body)
	return err
}

func TestLoad_otelのendpointはllmurlと同じ形だけ(t *testing.T) {
	for _, ok := range []string{"http://localhost:3000/api/public/otel", "http://127.0.0.1:4318", "https://otel.example/api/otel", "https://otel.example"} {
		if err := otelErr(t, "  endpoint: "+ok+"\n"); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, ng := range []string{"ftp://localhost/x", "http://u:p@localhost:3000", "http://localhost:3000/x?y=1", "http://localhost:3000/#a", "http:///x", "http://localhost:3000/a b"} {
		if err := otelErr(t, "  endpoint: \""+ng+"\"\n"); err == nil {
			t.Errorf("%q: no error", ng)
		}
	}
}

func TestLoad_このマシンの外のotelのendpointはhttpsだけ(t *testing.T) {
	err := otelErr(t, "  endpoint: http://otel.example/api/otel\n")
	if err == nil || !strings.Contains(err.Error(), "https") {
		t.Errorf("err = %v, want https が要るエラー", err)
	}
}

func TestResolve_otelのendpointの末尾のスラッシュは除く(t *testing.T) {
	r, err := loadOTel(t, "otel:\n  endpoint: http://localhost:4318/\n")
	if err != nil {
		t.Fatal(err)
	}
	if r.OTel.URL != "http://localhost:4318" || r.OTel.Endpoint.Path != "" {
		t.Errorf("URL = %q, Path = %q", r.OTel.URL, r.OTel.Endpoint.Path)
	}
}

func TestLoad_otelのendpointが空なのにほかの項目があればエラー(t *testing.T) {
	for _, body := range []string{"  signals: [traces]\n", "  capture_content: true\n", "  headers:\n    x-a: b\n"} {
		err := otelErr(t, body)
		if err == nil || !strings.Contains(err.Error(), "otel.endpoint") {
			t.Errorf("%q: err = %v, want otel.endpoint が要るエラー", body, err)
		}
	}
}

func TestLoad_otelのsignalsはtraces_metrics_logsだけ(t *testing.T) {
	ep := "  endpoint: http://localhost:4318\n"
	if err := otelErr(t, ep+"  signals: [traces, metrics, logs]\n"); err != nil {
		t.Errorf("all: %v", err)
	}
	for _, ng := range []string{"[spans]", "[traces, traces]", "[]", "[Traces]"} {
		if err := otelErr(t, ep+"  signals: "+ng+"\n"); err == nil {
			t.Errorf("%s: no error", ng)
		}
	}
}

func TestResolve_otelのsignalsとheadersとcapture_contentを持つ(t *testing.T) {
	r, err := loadOTel(t, "otel:\n  endpoint: http://localhost:3000/api/public/otel\n  signals: [traces, logs]\n  capture_content: true\n"+
		"  headers:\n    x-langfuse-ingestion-version: \"4\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.OTel.Signals, []string{"traces", "logs"}) || !r.OTel.CaptureContent ||
		!reflect.DeepEqual(r.OTel.Headers, map[string]string{"x-langfuse-ingestion-version": "4"}) {
		t.Errorf("OTel = %+v", *r.OTel)
	}
}

func TestLoad_otelのheadersの名前と値の形(t *testing.T) {
	ep := "  endpoint: http://localhost:4318\n  headers:\n"
	if err := otelErr(t, ep+"    x-langfuse-ingestion-version: \"4\"\n    X-Scope-OrgID: tenant-1\n"); err != nil {
		t.Errorf("ok: %v", err)
	}
	for _, ng := range []string{"    \"a b\": c\n", "    \"a:b\": c\n", "    \"\": c\n", "    x-a: \"b\\r\\nx-evil: 1\"\n", "    x-a: \"b\\u0000\"\n"} {
		if err := otelErr(t, ep+ng); err == nil {
			t.Errorf("%q: no error", ng)
		}
	}
}

func TestLoad_otelのheadersに認証のヘッダーは書けない(t *testing.T) {
	ep := "  endpoint: http://localhost:4318\n  headers:\n"
	for _, name := range []string{"Authorization", "authorization", "Proxy-Authorization", "Cookie", "X-Api-Key", "Api-Key"} {
		err := otelErr(t, ep+"    "+name+": secret\n")
		if err == nil || !strings.Contains(err.Error(), "moatly login otel") {
			t.Errorf("%s: err = %v, want moatly login otel を案内するエラー", name, err)
		}
	}
}

func TestLoad_otelのheadersに中継が決めるヘッダーは書けない(t *testing.T) {
	ep := "  endpoint: http://localhost:4318\n  headers:\n"
	for _, name := range []string{"Host", "Content-Type", "Content-Length", "Content-Encoding", "Transfer-Encoding", "Connection"} {
		if err := otelErr(t, ep+"    "+name+": x\n"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
