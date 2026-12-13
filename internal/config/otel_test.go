package config

// テストリスト（OpenTelemetry の送り先: 設定ファイルの otel:）
//   [x] otel: が無ければ Resolve の OTel は nil（何も起動しない）
//   [x] otel.endpoint を読み、Resolve が分解した宛先と既定（capture_content は false）を持つ
//   [x] endpoint は http(s)。ユーザー名・問い合わせ・# は不可（llm.url・MCP と同じ）
//   [x] このマシンの外の endpoint は https だけ
//   [x] endpoint の末尾の / は除く（goose が /v1/traces を足す）
//   [x] endpoint が空なのにほかの項目があればエラー（効かない設定を黙って受け入れない）
//   [x] 削った otel.headers・otel.signals を書いた設定はエラー（traces だけに固定した。知らない項目のエラー）
//   [x] capture_content を読む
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
	err := otelErr(t, "  capture_content: true\n")
	if err == nil || !strings.Contains(err.Error(), "otel.endpoint") {
		t.Errorf("err = %v, want otel.endpoint が要るエラー", err)
	}
}

func TestResolve_otelのcapture_contentを持つ(t *testing.T) {
	r, err := loadOTel(t, "otel:\n  endpoint: http://localhost:3000/api/public/otel\n  capture_content: true\n")
	if err != nil {
		t.Fatal(err)
	}
	if !r.OTel.CaptureContent {
		t.Errorf("OTel = %+v", *r.OTel)
	}
}

func TestLoad_削ったotelのheadersとsignalsを書いた設定はエラー(t *testing.T) {
	ep := "  endpoint: http://localhost:4318\n"
	for _, body := range []string{"  signals: [traces]\n", "  headers:\n    x-langfuse-ingestion-version: \"4\"\n"} {
		if err := otelErr(t, ep+body); err == nil {
			t.Errorf("%q: no error", body)
		}
	}
}
