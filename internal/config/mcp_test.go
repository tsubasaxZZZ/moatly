package config

// テストリスト（外の MCP: 設定とプロファイルの mcp:）
//   [x] 設定ファイルの mcp: <名前>: {url: ...} を読める
//   [x] MCP の名前は a-z・0-9・- だけ（先頭は英数字）。ほかはエラー
//   [x] developer は使えない（goose の組み込みの拡張と同じ名前）
//   [x] URL は http(s)。ユーザー名・問い合わせ・# は不可。パスは英数字と / . _ ~ - だけ
//   [x] このマシンの外の URL は https だけ（http ならエラー）
//   [x] URL のパスが空なら / とみなす
//   [x] プロファイルの mcp: も読める
//   [x] Resolve は設定の mcp と有効なプロファイルの mcp を名前の順に集め、どこに書いてあるかを持つ
//   [x] 有効でないプロファイルの mcp は入らない
//   [x] 同じ名前が設定とプロファイルにあればエラー（どこで重なったかを言う）
//   [x] 同じ名前が 2 つのプロファイルにあればエラー

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestLoad_設定ファイルのmcpを読める(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte("mcp:\n  docs:\n    url: https://mcp.example/mcp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.MCP["docs"].URL; got != "https://mcp.example/mcp" {
		t.Errorf("mcp.docs.url = %q", got)
	}
}

// loadMCP は、mcp: に name と url を 1 つ書いた設定ファイルを読む。
func loadMCP(t *testing.T, name, url string) error {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte("mcp:\n  "+strconv.Quote(name)+":\n    url: "+strconv.Quote(url)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(p)
	return err
}

func TestLoad_MCPの名前はa_z_0_9_ハイフンだけ(t *testing.T) {
	for _, ok := range []string{"docs", "my-docs", "a1", "1a"} {
		if err := loadMCP(t, ok, "https://mcp.example/mcp"); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, ng := range []string{"", "Docs", "my_docs", "-x", "a.b", "a/b", "日本"} {
		if err := loadMCP(t, ng, "https://mcp.example/mcp"); err == nil {
			t.Errorf("%q: no error", ng)
		}
	}
}

func TestLoad_MCPの名前developerは使えない(t *testing.T) {
	if err := loadMCP(t, "developer", "https://mcp.example/mcp"); err == nil {
		t.Error("no error")
	}
}

func TestParseMCPURL_URLの形(t *testing.T) {
	for _, ok := range []string{"https://mcp.example/mcp", "https://mcp.example:8443/v1/mcp", "http://localhost:11997/mcp", "http://127.0.0.1/mcp", "https://mcp.example"} {
		if _, err := ParseMCPURL(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, ng := range []string{"", "ftp://mcp.example/mcp", "https://u:p@mcp.example/mcp", "https://mcp.example/mcp?key=x",
		"https://mcp.example/mcp#x", "https:///mcp", "https://mcp.example/m%20cp", "https://mcp.example/a;b", "https://mcp.example:0/mcp"} {
		if _, err := ParseMCPURL(ng); err == nil {
			t.Errorf("%q: no error", ng)
		}
	}
}

func TestParseMCPURL_このマシンの外はhttpsだけ(t *testing.T) {
	if _, err := ParseMCPURL("http://mcp.example/mcp"); err == nil {
		t.Error("http outside this machine: no error")
	}
}

func TestParseMCPURL_パスが空ならスラッシュ(t *testing.T) {
	ep, err := ParseMCPURL("https://mcp.example")
	if err != nil || ep.Path != "/" || ep.Port != 443 || ep.Local {
		t.Errorf("%+v, %v", ep, err)
	}
}

func TestLoad_MCPのURLが正しくなければエラー(t *testing.T) {
	if err := loadMCP(t, "docs", "http://mcp.example/mcp"); err == nil {
		t.Error("no error")
	}
}

func TestEffective_mcpを書いた設定ファイルも読める(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte("mcp:\n  docs:\n    url: https://mcp.example/mcp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Effective(p, func(string) string { return "" }); err != nil {
		t.Error(err)
	}
}

func TestProfile_プロファイルのmcpも読める(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "work.yaml"), []byte("mcp:\n  tickets:\n    url: https://tickets.example/mcp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, ok, err := ProfileDir{Dir: dir}.Profile("work")
	if err != nil || !ok || p.MCP["tickets"].URL != "https://tickets.example/mcp" {
		t.Errorf("%+v, %v, %v", p, ok, err)
	}
}

func TestResolve_設定と有効なプロファイルのmcpを名前の順に集める(t *testing.T) {
	cfg := Default()
	cfg.MCP = map[string]MCPServer{"zeta": {URL: "https://z.example/mcp"}, "docs": {URL: "http://localhost:11997/mcp"}}
	profiles := fakeProfiles{
		"work":  {MCP: map[string]MCPServer{"tickets": {URL: "https://tickets.example/mcp"}}},
		"other": {MCP: map[string]MCPServer{"unused": {URL: "https://unused.example/mcp"}}},
	}
	got, err := Resolve(cfg, Flags{Profiles: []string{"work"}}, profiles)
	if err != nil {
		t.Fatal(err)
	}
	want := []ResolvedMCP{
		{Name: "docs", URL: "http://localhost:11997/mcp", Endpoint: Endpoint{Scheme: "http", Host: "localhost", Port: 11997, Path: "/mcp", Local: true}},
		{Name: "tickets", URL: "https://tickets.example/mcp", Endpoint: Endpoint{Scheme: "https", Host: "tickets.example", Port: 443, Path: "/mcp"}, Profile: "work"},
		{Name: "zeta", URL: "https://z.example/mcp", Endpoint: Endpoint{Scheme: "https", Host: "z.example", Port: 443, Path: "/mcp"}},
	}
	if !reflect.DeepEqual(got.MCP, want) {
		t.Errorf("MCP = %+v\nwant %+v", got.MCP, want)
	}
}

func TestResolve_同じ名前が設定とプロファイルにあればどこで重なったかを言うエラー(t *testing.T) {
	cfg := Default()
	cfg.MCP = map[string]MCPServer{"docs": {URL: "https://a.example/mcp"}}
	profiles := fakeProfiles{"work": {MCP: map[string]MCPServer{"docs": {URL: "https://b.example/mcp"}}}}
	_, err := Resolve(cfg, Flags{Profiles: []string{"work"}}, profiles)
	if err == nil || !strings.Contains(err.Error(), `"docs"`) || !strings.Contains(err.Error(), "the settings file") || !strings.Contains(err.Error(), `profile "work"`) {
		t.Errorf("err = %v", err)
	}
}

func TestResolve_同じ名前が2つのプロファイルにあればエラー(t *testing.T) {
	profiles := fakeProfiles{
		"a": {MCP: map[string]MCPServer{"docs": {URL: "https://a.example/mcp"}}},
		"b": {MCP: map[string]MCPServer{"docs": {URL: "https://a.example/mcp"}}},
	}
	_, err := Resolve(Default(), Flags{Profiles: []string{"a", "b"}}, profiles)
	if err == nil || !strings.Contains(err.Error(), `profile "a"`) || !strings.Contains(err.Error(), `profile "b"`) {
		t.Errorf("err = %v", err)
	}
}

func TestResolve_プロファイルのmcpの名前やURLが正しくなければエラー(t *testing.T) {
	for _, m := range []map[string]MCPServer{{"Bad": {URL: "https://a.example/mcp"}}, {"ok": {URL: "http://a.example/mcp"}}} {
		if _, err := Resolve(Default(), Flags{Profiles: []string{"p"}}, fakeProfiles{"p": {MCP: m}}); err == nil || !strings.Contains(err.Error(), `profile "p"`) {
			t.Errorf("%v: err = %v", m, err)
		}
	}
}
