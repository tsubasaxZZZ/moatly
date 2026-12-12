package cli

// テストリスト（moatly config: 見るだけ）
//   [x] ファイルの場所（設定ファイル・プロファイル・エージェント・置き場所）を ~ で短くして出す。設定ファイルがなければ (not found; defaults are used)
//   [x] プロファイルのフォルダの行に、使える名前を出す（なければ none）
//   [x] エージェントのフォルダの行に、組み込みの名前と、自作の名前を出す
//   [x] 値の行は、名前・値・出どころ。出どころの設定ファイルのパスは ~ で短くする
//   [x] 空の値は (none)
//   [x] runtime が auto なら、見つかったランタイムを括弧で添える（見つからなければ not found）
//   [x] llm.key は not set / set / 権限が広ければ chmod 600 の案内。出どころはキーのファイルの場所。中身は読まない
//   [x] llm.key がふつうのファイルでない（リンクなど）なら、そう出す
//   [x] llm.key を確かめられない（Lstat のほかのエラー）なら、not set と言わずにエラーを出す
//   [x] llm.ca_file（LLM の証明書を確かめるのに足す CA のファイル）を出す。文字の表示では ~ で短くする（--json は絶対パス）
//   [x] 名前の長い行（llm.insecure_skip_verify）でも、名前と値のあいだを空ける
//   [x] 最後に、値の変え方（設定ファイルを直す。柵を広げる値はそこでだけ）を出す
//   [x] --json は {"files": {...}, "values": [{"name","value","source"}]}
//   [x] 使える MCP（設定ファイルと、設定の profiles の分）を、名前・URL・書いてある場所・トークンの有無で出す。無ければ add の案内
//   [x] --json の mcp は [{"name","url","source","token"}]（無ければ []）
//   [x] MCP の名前が重なっていれば、MCP の節にその誤りを出す（ほかの値は出す）
//   [x] OpenTelemetry の送り先（otel:）を、endpoint・signals・headers の名前・capture_content・認証の有無で出す。無ければ設定の案内
//   [x] OpenTelemetry の認証は none / set / 権限が広ければ chmod 600 の案内（中身は読まない）
//   [x] --json の otel は {"endpoint","signals","headers","capture_content","credentials"}（無ければ null）
//   - 設定ファイルが正しくなければエラー（config.Effective のエラーをそのまま返す。最初から通るので書かない）
//   [x] moatly config・moatly config --json はサブコマンドが先に取る（起動しない）

import (
	"encoding/json"
	"errors"
	"github.com/tsubasaxZZZ/moatly/internal/launch"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// configHost は、一時のホームを使う moatly config の外の世界。ランタイムは podman が見つかる。
func configHost(t *testing.T) ConfigHost {
	t.Helper()
	home := t.TempDir()
	return ConfigHost{
		Getenv:      func(string) string { return "" },
		Home:        home,
		Lstat:       os.Lstat,
		FindRuntime: func(string) (string, error) { return "podman", nil },
	}
}

// showConfig は moatly config の文字の出力を返す。
func showConfig(t *testing.T, h ConfigHost) string {
	t.Helper()
	var out strings.Builder
	if err := ShowConfig(h, &out, false); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// line は、prefix で始まる行を返す。
func line(t *testing.T, out, prefix string) string {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	t.Fatalf("%q で始まる行がない:\n%s", prefix, out)
	return ""
}

func TestShowConfig_ファイルの場所を短くして出す(t *testing.T) {
	out := showConfig(t, configHost(t))
	for prefix, want := range map[string][]string{
		"Settings file": {"~/.config/moatly/config.yaml", "(not found; defaults are used)"},
		"Profiles":      {"~/.config/moatly/profiles/"},
		"Agents":        {"~/.config/moatly/agents/"},
		"Data":          {"~/.local/share/moatly"},
	} {
		got := strings.Fields(line(t, out, prefix+" "))
		joined := strings.Join(got, " ")
		for _, w := range want {
			if !strings.Contains(joined, w) {
				t.Errorf("%s の行 = %q, want %q を含む", prefix, joined, w)
			}
		}
	}
}

// put は、一時のホームの下にファイルを置く。
func put(t *testing.T, h ConfigHost, rel, body string, mode fs.FileMode) string {
	t.Helper()
	p := filepath.Join(h.Home, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestShowConfig_プロファイルの行に使える名前を出す(t *testing.T) {
	h := configHost(t)
	if got := line(t, showConfig(t, h), "Profiles "); !strings.HasSuffix(got, "(available: none)") {
		t.Errorf("Profiles の行 = %q, want (available: none)", got)
	}
	put(t, h, ".config/moatly/profiles/redhat.yaml", "egress: []\n", 0o644)
	put(t, h, ".config/moatly/profiles/docs.yaml", "egress: []\n", 0o644)
	if got := line(t, showConfig(t, h), "Profiles "); !strings.HasSuffix(got, "(available: docs, redhat)") {
		t.Errorf("Profiles の行 = %q, want (available: docs, redhat)", got)
	}
}

func TestShowConfig_エージェントの行に組み込みと自作の名前を出す(t *testing.T) {
	h := configHost(t)
	if got := line(t, showConfig(t, h), "Agents "); !strings.HasSuffix(got, "(built in: goose)") {
		t.Errorf("Agents の行 = %q, want (built in: goose)", got)
	}
	put(t, h, ".config/moatly/agents/mine.yaml", "name: mine\n", 0o644)
	if got := line(t, showConfig(t, h), "Agents "); !strings.HasSuffix(got, "(built in: goose; yours: mine)") {
		t.Errorf("Agents の行 = %q, want (built in: goose; yours: mine)", got)
	}
}

func TestShowConfig_値の行は名前と値と出どころ(t *testing.T) {
	h := configHost(t)
	put(t, h, ".config/moatly/config.yaml", "llm:\n  context: 65536\n", 0o644)
	h.Getenv = func(k string) string {
		if k == "MOATLY_LLM_MODEL" {
			return "llama3"
		}
		return ""
	}
	out := showConfig(t, h)
	for name, want := range map[string][]string{
		"llm.url":     {"llm.url", "http://localhost:11434/v1", "default"},
		"llm.model":   {"llm.model", "llama3", "MOATLY_LLM_MODEL"},
		"llm.context": {"llm.context", "65536", "~/.config/moatly/config.yaml"},
	} {
		if got := strings.Fields(line(t, out, name+" ")); strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("%s の行 = %q, want %q", name, got, want)
		}
	}
	if strings.Contains(out, "(not found") {
		t.Errorf("設定ファイルがあるのに not found と出る:\n%s", out)
	}
}

func TestShowConfig_空の値はnoneと出す(t *testing.T) {
	out := showConfig(t, configHost(t))
	for _, name := range []string{"profiles", "remote_approved"} {
		if got := strings.Fields(line(t, out, name+" ")); strings.Join(got, " ") != name+" (none) default" {
			t.Errorf("%s の行 = %q", name, got)
		}
	}
}

func TestShowConfig_runtimeがautoなら見つかったランタイムを添える(t *testing.T) {
	h := configHost(t)
	if got := strings.Join(strings.Fields(line(t, showConfig(t, h), "runtime ")), " "); got != "runtime auto (podman) default" {
		t.Errorf("runtime の行 = %q", got)
	}
	h.FindRuntime = func(string) (string, error) { return "", errors.New("container runtime not found") }
	if got := strings.Join(strings.Fields(line(t, showConfig(t, h), "runtime ")), " "); got != "runtime auto (not found) default" {
		t.Errorf("runtime の行 = %q", got)
	}
}

// keyLine は llm.key の行を、空白を 1 つに詰めて返す。
func keyLine(t *testing.T, h ConfigHost) string {
	t.Helper()
	return strings.Join(strings.Fields(line(t, showConfig(t, h), "llm.key ")), " ")
}

func TestShowConfig_llmkeyは有無だけを出しキーの場所を出どころにする(t *testing.T) {
	h := configHost(t)
	const where = "~/.local/share/moatly/llm/key"
	if got := keyLine(t, h); got != "llm.key not set "+where {
		t.Errorf("llm.key の行 = %q", got)
	}
	put(t, h, ".local/share/moatly/llm/key", "sk-dummy-config", 0o600)
	out := showConfig(t, h)
	if got := keyLine(t, h); got != "llm.key set "+where {
		t.Errorf("llm.key の行 = %q", got)
	}
	if strings.Contains(out, "sk-dummy") {
		t.Errorf("キーの中身が出た:\n%s", out)
	}
	// llm.key は llm.context のすぐあと
	if i, j := strings.Index(out, "llm.context "), strings.Index(out, "llm.key "); j < i {
		t.Errorf("llm.key が llm.context より前:\n%s", out)
	}
}

func TestShowConfig_llmkeyの権限が広ければchmod600を案内する(t *testing.T) {
	h := configHost(t)
	p := put(t, h, ".local/share/moatly/llm/key", "sk-dummy-config", 0o644)
	want := "llm.key set (mode 0644; run chmod 600 " + p + ") ~/.local/share/moatly/llm/key"
	if got := keyLine(t, h); got != want {
		t.Errorf("llm.key の行 = %q, want %q", got, want)
	}
}

func TestShowConfig_llmkeyがふつうのファイルでなければそう出す(t *testing.T) {
	h := configHost(t)
	target := put(t, h, "elsewhere", "sk-dummy-config", 0o600)
	link := filepath.Join(h.Home, ".local/share/moatly/llm/key")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	want := "llm.key not a regular file (remove it, then run moatly login llm) ~/.local/share/moatly/llm/key"
	if got := keyLine(t, h); got != want {
		t.Errorf("llm.key の行 = %q, want %q", got, want)
	}
}

func TestShowConfig_llmkeyを確かめられなければnotsetと言わない(t *testing.T) {
	h := configHost(t)
	h.Lstat = func(p string) (fs.FileInfo, error) {
		if strings.HasSuffix(p, filepath.Join("llm", "key")) {
			return nil, &fs.PathError{Op: "lstat", Path: p, Err: fs.ErrPermission}
		}
		return os.Lstat(p)
	}
	if got := keyLine(t, h); !strings.HasPrefix(got, "llm.key unknown (") || !strings.Contains(got, "permission denied") {
		t.Errorf("llm.key の行 = %q, want unknown (... permission denied)", got)
	}
}

func TestShowConfig_最後に値の変え方を出す(t *testing.T) {
	const want = "\n\nTo change a value, edit the settings file. Fields that widen the\nsandbox or change whom it trusts (profiles, workdir, remote_approved,\nllm.ca_file, llm.insecure_skip_verify, otel) can be set only there.\n"
	if out := showConfig(t, configHost(t)); !strings.HasSuffix(out, want) {
		t.Errorf("最後が違う:\n%s", out)
	}
}

func TestShowConfig_jsonはfilesとvaluesを出す(t *testing.T) {
	h := configHost(t)
	cfg := put(t, h, ".config/moatly/config.yaml", "llm:\n  context: 65536\n", 0o644)
	var out strings.Builder
	if err := ShowConfig(h, &out, true); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Files  map[string]any `json:"files"`
		Values []struct {
			Name, Value, Source string
		} `json:"values"`
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatalf("JSON でない: %v\n%s", err, out.String())
	}
	dir := filepath.Dir(cfg)
	wantFiles := map[string]any{
		"settings":           cfg,
		"settings_found":     true,
		"profiles":           filepath.Join(dir, "profiles"),
		"profiles_available": []any{},
		"agents":             filepath.Join(dir, "agents"),
		"agents_built_in":    []any{"goose"},
		"agents_yours":       []any{},
		"data":               filepath.Join(h.Home, ".local/share/moatly"),
	}
	if !reflect.DeepEqual(got.Files, wantFiles) {
		t.Errorf("files =\n%v\nwant\n%v", got.Files, wantFiles)
	}
	names := []string{}
	for _, v := range got.Values {
		names = append(names, v.Name)
	}
	if want := []string{"llm.url", "llm.model", "llm.context", "llm.key", "runtime", "agent", "workdir", "profiles", "remote_approved", "llm.ca_file", "llm.insecure_skip_verify"}; !reflect.DeepEqual(names, want) {
		t.Errorf("values の名前 = %v, want %v", names, want)
	}
	// 出どころのパスは短くしない（スクリプトで使えるように）。空の値は空のまま
	if v := got.Values[2]; v.Value != "65536" || v.Source != cfg {
		t.Errorf("llm.context = %+v", v)
	}
	if v := got.Values[8]; v.Value != "" || v.Source != "default" {
		t.Errorf("remote_approved = %+v", v)
	}
}

// runConfigCmd は、args でコマンドを実行し、config に渡された --json を返す。起動が呼ばれたら失敗にする。
func runConfigCmd(t *testing.T, args ...string) (jsonOut, called bool, err error) {
	t.Helper()
	cmd := NewCommand(func(launch.Options) error {
		t.Fatalf("起動が呼ばれた: %q", args)
		return nil
	}, func(bool) error { return nil })
	AddConfig(cmd, func(j bool) error {
		jsonOut, called = j, true
		return nil
	})
	cmd.SetOut(&strings.Builder{})
	cmd.SetErr(&strings.Builder{})
	cmd.SetArgs(args)
	err = cmd.Execute()
	return jsonOut, called, err
}

func TestAddConfig_configはサブコマンドが先に取る(t *testing.T) {
	if j, called, err := runConfigCmd(t, "config"); err != nil || !called || j {
		t.Errorf("config: called = %v, json = %v, err = %v", called, j, err)
	}
	if j, called, err := runConfigCmd(t, "config", "--json"); err != nil || !called || !j {
		t.Errorf("config --json: called = %v, json = %v, err = %v", called, j, err)
	}
	if _, _, err := runConfigCmd(t, "config", "llm.url"); err == nil {
		t.Error("config に引数を付けてもエラーにならない（値を変えるコマンドはない）")
	}
}

func TestShowConfig_使えるMCPを名前とURLと場所とトークンの有無で出す(t *testing.T) {
	h := configHost(t)
	put(t, h, ".config/moatly/config.yaml", "profiles: [work]\nmcp:\n  docs:\n    url: https://mcp.example/mcp\n", 0o600)
	put(t, h, ".config/moatly/profiles/work.yaml", "mcp:\n  tickets:\n    url: https://t.example/mcp\n", 0o600)
	put(t, h, ".config/moatly/profiles/other.yaml", "mcp:\n  unused:\n    url: https://u.example/mcp\n", 0o600)
	put(t, h, ".local/share/moatly/mcp/"+launch.MCPHash("https://mcp.example/mcp")+"/token", "secret-token", 0o600)
	out := showConfig(t, h)
	want := "\nMCP servers (through moatly's relay; see moatly mcp list for all)\n" +
		"  docs      https://mcp.example/mcp   ~/.config/moatly/config.yaml          token\n" +
		"  tickets   https://t.example/mcp     ~/.config/moatly/profiles/work.yaml   none\n"
	if !strings.Contains(out, want) {
		t.Errorf("out =\n%s\nwant\n%s", out, want)
	}
	if strings.Contains(out, "unused") || strings.Contains(out, "secret-token") {
		t.Errorf("out = %s", out)
	}
	if out := showConfig(t, configHost(t)); !strings.Contains(out, "\nMCP servers: none (add one with moatly mcp add <name> <url>)\n") {
		t.Errorf("none: out = %s", out)
	}
}

func TestShowConfig_jsonのmcpは名前とURLと場所とトークンの有無(t *testing.T) {
	h := configHost(t)
	cfg := put(t, h, ".config/moatly/config.yaml", "mcp:\n  docs:\n    url: https://mcp.example/mcp\n", 0o600)
	var out strings.Builder
	if err := ShowConfig(h, &out, true); err != nil {
		t.Fatal(err)
	}
	var got struct {
		MCP []map[string]string `json:"mcp"`
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	want := []map[string]string{{"name": "docs", "url": "https://mcp.example/mcp", "source": cfg, "token": "none"}}
	if !reflect.DeepEqual(got.MCP, want) {
		t.Errorf("mcp = %v, want %v", got.MCP, want)
	}
	out.Reset()
	if err := ShowConfig(configHost(t), &out, true); err != nil || !strings.Contains(out.String(), `"mcp": []`) {
		t.Errorf("none: %v %s", err, out.String())
	}
}

func TestShowConfig_MCPの名前が重なっていればMCPの節に誤りを出す(t *testing.T) {
	h := configHost(t)
	put(t, h, ".config/moatly/config.yaml", "profiles: [work]\nmcp:\n  docs:\n    url: https://a.example/mcp\n", 0o600)
	put(t, h, ".config/moatly/profiles/work.yaml", "mcp:\n  docs:\n    url: https://b.example/mcp\n", 0o600)
	out := showConfig(t, h)
	if !strings.Contains(out, "MCP servers: error: MCP server \"docs\" is defined in both") || !strings.Contains(out, "llm.url ") {
		t.Errorf("out = %s", out)
	}
}

func TestShowConfig_ca_fileを出し文字の表示ではホームを短くする(t *testing.T) {
	h := configHost(t)
	cfg := filepath.Join(h.Home, ".config", "moatly", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("llm:\n  url: https://llm.example.com/v1\n  remote_approved: https://llm.example.com/v1\n  ca_file: corp-ca.pem\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := showConfig(t, h)
	var line string
	for _, l := range strings.Split(out, "\n") {
		if line == "" && strings.HasPrefix(l, "llm.ca_file") {
			line = strings.Join(strings.Fields(l), " ")
		}
	}
	if want := "llm.ca_file ~/.config/moatly/corp-ca.pem ~/.config/moatly/config.yaml"; line != want {
		t.Errorf("llm.ca_file の行 = %q, want %q\n%s", line, want, out)
	}
}

func TestShowConfig_名前の長い行でも名前と値のあいだを空ける(t *testing.T) {
	out := showConfig(t, configHost(t))
	if got := line(t, out, "llm.insecure_skip_verify"); !strings.HasPrefix(got, "llm.insecure_skip_verify  false") {
		t.Errorf("行 = %q, want 名前のあとに空白 2 つと値", got)
	}
	// ほかの行も同じ幅に揃う
	if got := line(t, out, "llm.url"); !strings.HasPrefix(got, "llm.url                   http://") {
		t.Errorf("行 = %q, want 名前の幅を一番長い名前に揃える", got)
	}
}

func TestShowConfig_OpenTelemetryの送り先と認証の有無を出す(t *testing.T) {
	h := configHost(t)
	put(t, h, ".config/moatly/config.yaml", "otel:\n  endpoint: http://localhost:3000/api/public/otel\n  signals: [traces, logs]\n"+
		"  headers:\n    x-langfuse-ingestion-version: \"4\"\n", 0o600)
	out := showConfig(t, h)
	want := "\nOpenTelemetry (through moatly's relay)\n" +
		"  endpoint          http://localhost:3000/api/public/otel\n" +
		"  signals           traces, logs\n" +
		"  headers           x-langfuse-ingestion-version\n" +
		"  capture_content   false\n" +
		"  credentials       none (run moatly login otel if the endpoint needs them)\n"
	if !strings.Contains(out, want) {
		t.Errorf("out =\n%s\nwant\n%s", out, want)
	}
	put(t, h, ".local/share/moatly/otel/auth", "Basic c2VjcmV0", 0o600)
	if out := showConfig(t, h); !strings.Contains(out, "  credentials       set\n") || strings.Contains(out, "c2VjcmV0") {
		t.Errorf("set: out = %s", out)
	}
	p := put(t, h, ".local/share/moatly/otel/auth", "Basic c2VjcmV0", 0o644)
	if out := showConfig(t, h); !strings.Contains(out, "chmod 600 "+p) {
		t.Errorf("0644: out = %s", out)
	}
	if out := showConfig(t, configHost(t)); !strings.Contains(out, "\nOpenTelemetry: off (set otel.endpoint in the settings file to send the agent's traces)\n") {
		t.Errorf("off: out = %s", out)
	}
}

func TestShowConfig_jsonのotelは送り先と認証の有無で無ければnull(t *testing.T) {
	h := configHost(t)
	put(t, h, ".config/moatly/config.yaml", "otel:\n  endpoint: http://localhost:4318\n  capture_content: true\n", 0o600)
	var out strings.Builder
	if err := ShowConfig(h, &out, true); err != nil {
		t.Fatal(err)
	}
	var got struct {
		OTel map[string]any `json:"otel"`
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"endpoint": "http://localhost:4318", "signals": []any{"traces"}, "headers": []any{}, "capture_content": true, "credentials": "none"}
	if !reflect.DeepEqual(got.OTel, want) {
		t.Errorf("otel = %v, want %v", got.OTel, want)
	}
	out.Reset()
	if err := ShowConfig(configHost(t), &out, true); err != nil || !strings.Contains(out.String(), `"otel": null`) {
		t.Errorf("off: %v %s", err, out.String())
	}
}
