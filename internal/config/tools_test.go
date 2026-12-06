package config

// テストリスト（プロファイルでエージェントにツールを足す: packages・tools・containerfile・state）
//   [x] プロファイルの state を読み、有効なプロファイルの分をプロファイルの順に集める（同じパスは 1 つ）
//   [x] state は /home/agent からの相対パス。空・絶対パス・..・. だけ・記号を含むものはエラー
//   [x] state どうしが親子になればエラー（同じプロファイルの中でも、ほかのプロファイルとでも）。親の state の中に子のマウントの元を置き換えるリンクを作らせない
//   [x] プロファイルの packages・tools・containerfile を読める
//   [x] containerfile の相対パスはプロファイルのフォルダからの絶対パスになる。絶対パスはそのまま
//   [x] 有効なプロファイルの packages を集め、重複を除いて並べる
//   [x] packages の名前がオプションや空白を含めばエラー
//   [x] 有効なプロファイルの tools を集める
//   [x] tools の url は https だけ
//   [x] tools の sha256 は 64 桁の 16 進で、小文字に揃える
//   [x] tools は amd64・arm64 の少なくとも 1 つが要る
//   [x] tools の name は ^[a-z0-9][a-z0-9._-]*$
//   [x] 同じ name が 2 つのプロファイルにあり中身が違えばエラー。同じなら 1 つにまとめる
//   [x] bin は相対パスで .. を含まない
//   [x] アーカイブでない url（単体のバイナリ）に bin を書いたらエラー
//   [x] 有効なプロファイルの containerfile をプロファイルの順に集める。絶対パスでなければエラー
//   [x] ツールの知らないフィールドはエラー
//   [x] 例の examples/profiles/docs.yaml は検証を通る（例が壊れていないことの確かめ）

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const omcSHA = "c1993f1f198538e5e7a46b894f6b6b5a5b960c5eca8dfe938c1b892d3f87eef1"

func TestProfileDir_packagesとtoolsとcontainerfileを読める(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "x.yaml"), `packages: [nmap]
tools:
  - name: omc
    bin: omc
    amd64: { url: https://example.com/omc.tar.gz, sha256: `+omcSHA+` }
containerfile: /abs/Containerfile
state: [.omc]
`)
	p, ok, err := ProfileDir{Dir: dir}.Profile("x")
	if err != nil || !ok {
		t.Fatalf("Profile() ok = %v, error = %v", ok, err)
	}
	want := Profile{
		Packages:      []string{"nmap"},
		Tools:         []Tool{{Name: "omc", Bin: "omc", AMD64: &Download{URL: "https://example.com/omc.tar.gz", SHA256: omcSHA}}},
		Containerfile: "/abs/Containerfile",
		State:         []string{".omc"},
	}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("Profile() = %+v, want %+v", p, want)
	}
}

func TestProfileDir_containerfileの相対パスはプロファイルのフォルダからの絶対パスになる(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "rel.yaml"), "containerfile: redhat/Containerfile\n")
	writeFile(t, filepath.Join(dir, "abs.yaml"), "containerfile: /opt/x/Containerfile\n")
	for name, want := range map[string]string{
		"rel": filepath.Join(dir, "redhat", "Containerfile"),
		"abs": "/opt/x/Containerfile",
	} {
		p, _, err := ProfileDir{Dir: dir}.Profile(name)
		if err != nil || p.Containerfile != want {
			t.Errorf("Profile(%q).Containerfile = %q, %v, want %q", name, p.Containerfile, err, want)
		}
	}
}

// resolveProfiles は、cfg.Profiles に names を入れて Resolve する。
func resolveProfiles(src fakeProfiles, names ...string) (Resolved, error) {
	cfg := Default()
	cfg.Profiles = names
	return Resolve(cfg, Flags{}, src)
}

func TestResolve_有効なプロファイルのpackagesを集め重複を除いて並べる(t *testing.T) {
	src := fakeProfiles{"a": {Packages: []string{"nmap", "strace"}}, "b": {Packages: []string{"bind-utils", "nmap"}}}
	got, err := resolveProfiles(src, "a", "b")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	want := []string{"bind-utils", "nmap", "strace"}
	if !reflect.DeepEqual(got.Packages, want) {
		t.Errorf("Packages = %v, want %v", got.Packages, want)
	}
}

func TestResolve_packagesの名前がオプションや空白を含めばエラー(t *testing.T) {
	for _, pkg := range []string{"--nogpgcheck", "nmap strace", "", "-y", "a;b", "python3-pip"} {
		_, err := resolveProfiles(fakeProfiles{"a": {Packages: []string{pkg}}}, "a")
		if ok := pkg == "python3-pip"; (err == nil) != ok {
			t.Errorf("packages %q: error = %v", pkg, err)
		}
	}
}

// omcTool は、検証を通る形のツール（テストごとに一部を変えて使う）。
func omcTool() Tool {
	return Tool{
		Name:  "omc",
		Bin:   "omc",
		AMD64: &Download{URL: "https://example.com/omc_amd64.tar.gz", SHA256: omcSHA},
		ARM64: &Download{URL: "https://example.com/omc_arm64.tar.gz", SHA256: omcSHA},
	}
}

func TestResolve_有効なプロファイルのtoolsを集める(t *testing.T) {
	yq := Tool{Name: "yq", AMD64: &Download{URL: "https://example.com/yq_linux_amd64", SHA256: omcSHA}}
	src := fakeProfiles{"a": {Tools: []Tool{omcTool()}}, "b": {Tools: []Tool{yq}}}
	got, err := resolveProfiles(src, "a", "b")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if want := []Tool{omcTool(), yq}; !reflect.DeepEqual(got.Tools, want) {
		t.Errorf("Tools = %+v, want %+v", got.Tools, want)
	}
}

// resolveTool は、ツールを 1 つだけ持つプロファイルで Resolve する。
func resolveTool(tool Tool) (Resolved, error) {
	return resolveProfiles(fakeProfiles{"a": {Tools: []Tool{tool}}}, "a")
}

func TestResolve_toolsのurlはhttpsだけ(t *testing.T) {
	for _, u := range []string{"http://example.com/omc.tar.gz", "ftp://example.com/omc", "file:///etc/passwd", "https:///omc", "https://example.com/a b", "https://example.com/'$(id)'", ""} {
		tool := omcTool()
		tool.ARM64.URL = u
		if _, err := resolveTool(tool); err == nil {
			t.Errorf("url %q: error = nil, want error", u)
		}
	}
}

func TestResolve_toolsのsha256は64桁の16進でなければエラー(t *testing.T) {
	for _, s := range []string{"", "abc", omcSHA + "0", omcSHA[:63] + "g", "sha256:" + omcSHA} {
		tool := omcTool()
		tool.AMD64.SHA256 = s
		if _, err := resolveTool(tool); err == nil {
			t.Errorf("sha256 %q: error = nil, want error", s)
		}
	}
}

func TestResolve_toolsのsha256は小文字に揃える(t *testing.T) {
	tool := omcTool()
	tool.AMD64.SHA256 = strings.ToUpper(omcSHA)
	got, err := resolveTool(tool)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if s := got.Tools[0].AMD64.SHA256; s != omcSHA {
		t.Errorf("sha256 = %q, want %q", s, omcSHA)
	}
}

func TestResolve_toolsはamd64とarm64の少なくとも1つが要る(t *testing.T) {
	tool := omcTool()
	tool.AMD64, tool.ARM64 = nil, nil
	if _, err := resolveTool(tool); err == nil {
		t.Error("error = nil, want error")
	}
	tool.ARM64 = omcTool().ARM64
	if _, err := resolveTool(tool); err != nil {
		t.Errorf("arm64 だけ: error = %v", err)
	}
}

func TestResolve_toolsのnameは小文字と数字と記号の決まった形だけ(t *testing.T) {
	for name, ok := range map[string]bool{"omc": true, "yq4": true, "oc-mirror": true, "a.b_c": true,
		"": false, "Omc": false, "-x": false, ".x": false, "a/b": false, "a b": false} {
		tool := omcTool()
		tool.Name = name
		if _, err := resolveTool(tool); (err == nil) != ok {
			t.Errorf("name %q: error = %v", name, err)
		}
	}
}

func TestResolve_同じ名前のツールが2つのプロファイルにあり中身が違えばエラー(t *testing.T) {
	other := omcTool()
	other.ARM64 = &Download{URL: "https://example.com/omc_v2_arm64.tar.gz", SHA256: omcSHA}
	_, err := resolveProfiles(fakeProfiles{"a": {Tools: []Tool{omcTool()}}, "b": {Tools: []Tool{other}}}, "a", "b")
	if err == nil || !strings.Contains(err.Error(), `"omc"`) {
		t.Errorf("error = %v, want ツールの名前を含むエラー", err)
	}
}

func TestResolve_同じ名前で同じ中身のツールは1つにまとめる(t *testing.T) {
	upper := omcTool()
	upper.AMD64 = &Download{URL: upper.AMD64.URL, SHA256: strings.ToUpper(omcSHA)}
	got, err := resolveProfiles(fakeProfiles{"a": {Tools: []Tool{omcTool()}}, "b": {Tools: []Tool{upper}}}, "a", "b")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if want := []Tool{omcTool()}; !reflect.DeepEqual(got.Tools, want) {
		t.Errorf("Tools = %+v, want %+v", got.Tools, want)
	}
}

func TestResolve_binは相対パスで点点を含まない(t *testing.T) {
	for bin, ok := range map[string]bool{"omc": true, "./omc": true, "omc_Linux/omc": true,
		"/usr/bin/omc": false, "../omc": false, "a/../../omc": false, "a b": false, "a'b": false, "-omc": false} {
		tool := omcTool()
		tool.Bin = bin
		if _, err := resolveTool(tool); (err == nil) != ok {
			t.Errorf("bin %q: error = %v", bin, err)
		}
	}
}

func TestResolve_アーカイブでないurlにbinを書いたらエラーでアーカイブならbinが要る(t *testing.T) {
	cases := []struct {
		url, bin string
		ok       bool
	}{
		{"https://example.com/yq_linux_amd64", "", true},
		{"https://example.com/yq_linux_amd64", "yq", false},
		{"https://example.com/omc.tar.gz", "omc", true},
		{"https://example.com/omc.tgz", "omc", true},
		{"https://example.com/omc.tar.bz2", "omc", true},
		{"https://example.com/omc.tar.xz", "omc", true},
		{"https://example.com/omc.tar.gz", "", false},
	}
	for _, c := range cases {
		tool := Tool{Name: "x", Bin: c.bin, AMD64: &Download{URL: c.url, SHA256: omcSHA}}
		if _, err := resolveTool(tool); (err == nil) != c.ok {
			t.Errorf("url %q bin %q: error = %v", c.url, c.bin, err)
		}
	}
}

func TestDownload_Archiveはurlの末尾でアーカイブの種類を見分ける(t *testing.T) {
	for url, want := range map[string]string{
		"https://e.com/a.tar.gz": "gz", "https://e.com/a.tgz": "gz", "https://e.com/a.tar.bz2": "bz2",
		"https://e.com/a.tar.xz": "xz", "https://e.com/a": "", "https://e.com/a.zip": "", "https://e.com/a.gz": "",
	} {
		if got := (Download{URL: url}).Archive(); got != want {
			t.Errorf("Archive(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestResolve_有効なプロファイルのcontainerfileをプロファイルの順に集める(t *testing.T) {
	src := fakeProfiles{"a": {Containerfile: "/p/a/Containerfile"}, "b": {}, "c": {Containerfile: "/p/c/Containerfile"}}
	got, err := resolveProfiles(src, "c", "b", "a")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if want := []string{"/p/c/Containerfile", "/p/a/Containerfile"}; !reflect.DeepEqual(got.Containerfiles, want) {
		t.Errorf("Containerfiles = %v, want %v", got.Containerfiles, want)
	}
}

func TestResolve_containerfileが絶対パスでなければエラー(t *testing.T) {
	if _, err := resolveProfiles(fakeProfiles{"a": {Containerfile: "Containerfile"}}, "a"); err == nil {
		t.Error("error = nil, want error")
	}
}

func TestProfileDir_ツールの知らないフィールドはエラー(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.yaml"), "tools:\n  - name: omc\n    amd64: { url: https://e.com/omc, sha256: "+omcSHA+", md5: x }\n")
	writeFile(t, filepath.Join(dir, "b.yaml"), "tools:\n  - name: omc\n    x86_64: { url: https://e.com/omc, sha256: "+omcSHA+" }\n")
	for _, n := range []string{"a", "b"} {
		if _, _, err := (ProfileDir{Dir: dir}).Profile(n); err == nil {
			t.Errorf("Profile(%q) error = nil, want error", n)
		}
	}
}

func TestResolve_例のdocsのプロファイルは検証を通りドキュメントのサイトとyqを足す(t *testing.T) {
	cfg := Default()
	cfg.Profiles = []string{"docs"}
	got, err := Resolve(cfg, Flags{}, ProfileDir{Dir: filepath.Join("..", "..", "examples", "profiles")})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	var names []string
	for _, tool := range got.Tools {
		names = append(names, tool.Name)
	}
	if !reflect.DeepEqual(names, []string{"yq"}) || !reflect.DeepEqual(got.Egress, []string{"docs.python.org:443", "pkg.go.dev:443"}) {
		t.Errorf("Tools = %v, Egress = %v", names, got.Egress)
	}
}

func TestResolve_有効なプロファイルのstateをプロファイルの順に集め同じパスは1つにまとめる(t *testing.T) {
	src := fakeProfiles{"a": {State: []string{".omc", ".cache/x"}}, "b": {State: []string{".kube", ".omc"}}}
	got, err := resolveProfiles(src, "a", "b")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if want := []string{".omc", ".cache/x", ".kube"}; !reflect.DeepEqual(got.State, want) {
		t.Errorf("State = %v, want %v", got.State, want)
	}
}

func TestResolve_stateはhome_agentからの相対パスで空や絶対パスや点点や点だけや記号はエラー(t *testing.T) {
	for st, ok := range map[string]bool{".omc": true, ".cache/omc": true, "work-dir_1": true,
		"": false, "/home/agent/.omc": false, "..": false, "../x": false, ".omc/../..": false, ".": false, "./.omc": false,
		".omc/": false, "a b": false, "a'b": false, "-x": false, "a,b": false} {
		_, err := resolveProfiles(fakeProfiles{"a": {State: []string{st}}}, "a")
		if (err == nil) != ok {
			t.Errorf("state %q: error = %v", st, err)
		}
	}
}

func TestResolve_stateどうしが親子になればプロファイルをまたいでもエラー(t *testing.T) {
	// 親の state に書けるエージェントが、子の state のマウントの元をリンクに置き換え、次の起動でホストの別の場所をマウントさせないため
	for _, c := range []struct {
		src  fakeProfiles
		want []string
	}{
		{fakeProfiles{"a": {State: []string{".omc"}}, "b": {State: []string{".omc/x"}}}, []string{".omc", ".omc/x"}},
		{fakeProfiles{"a": {State: []string{".cache/x/y"}}, "b": {State: []string{".cache/x"}}}, []string{".cache/x/y", ".cache/x"}},
		{fakeProfiles{"a": {State: []string{".omc", ".omc/x"}}, "b": {}}, []string{".omc", ".omc/x"}},
	} {
		_, err := resolveProfiles(c.src, "a", "b")
		if err == nil {
			t.Errorf("%v: error = nil, want 親子の state のエラー", c.src)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("error = %v, want %q を含む", err, w)
			}
		}
	}
	// 兄弟や、名前の頭が同じだけのパスはよい
	if _, err := resolveProfiles(fakeProfiles{"a": {State: []string{".cache/x", ".omc"}}, "b": {State: []string{".cache/y", ".omcx"}}}, "a", "b"); err != nil {
		t.Errorf("兄弟のパス: error = %v", err)
	}
}
