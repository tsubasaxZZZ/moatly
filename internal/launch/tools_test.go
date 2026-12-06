package launch

// テストリスト（プロファイルの packages・tools・containerfile をエージェントのイメージに重ねる）
//   [x] packages があれば、1 つの dnf の層で入れる。なければ dnf を使わない
//   [x] tools のアーカイブは、ダウンロード・SHA256 の照合・bin の取り出しをして /usr/local/bin/<name> に置く
//   [x] tools の単体のバイナリは、照合してそのまま /usr/local/bin/<name> に置く
//   [x] ビルドするアーキテクチャのダウンロードが無ければ、ツールの名前とアーキテクチャを言って止める
//   [x] 重ねた層は root で入れ、最後に agent のユーザーに戻す
//   [x] イメージのハッシュは、土台のハッシュ・packages・tools・containerfile の中身で決まる
//   [x] プロファイルに足すものが無ければ、土台のイメージをそのまま使い、何も作らない
//   [x] packages・tools があれば、土台を BASE に渡して層を作り、ハッシュのタグとラベルを付ける
//   [x] 同じハッシュのラベルのイメージがあれば作らない
//   [x] containerfile は tools の層のあとにプロファイルの順で重ね、BASE に直前のイメージを渡す。コンテキストはそのフォルダ
//   [x] containerfile が ARG BASE と FROM ${BASE} で始まらなければ、ファイルの場所を言って止める
//   [x] 途中のイメージのタグは、作り終えたら外す
//   [x] Run は重ねたイメージでエージェントを起動する
//   [x] Run はエージェントのコンテナに --user 1000:1000 を必ず渡す（containerfile で USER root にされても root で動かさない）
//   [x] 重ねたイメージに、有効なプロファイルの名前のラベルを付ける（moatly down の表示だけ。ハッシュには入れない）
//   [x] Run は有効なプロファイルの名前を重ねるものに渡す

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/runtime"
)

const testSHA = "c1993f1f198538e5e7a46b894f6b6b5a5b960c5eca8dfe938c1b892d3f87eef1"

func TestToolsContainerfile_packagesがあれば1つのdnfの層で入れなければdnfを使わない(t *testing.T) {
	got := ToolsContainerfile([]string{"bind-utils", "nmap"}, nil)
	if !strings.Contains(got, "\nRUN dnf install -y --setopt=install_weak_deps=False bind-utils nmap && dnf clean all\n") {
		t.Errorf("Containerfile に dnf の層がない:\n%s", got)
	}
	if got := ToolsContainerfile(nil, nil); strings.Contains(got, "dnf") {
		t.Errorf("packages が無いのに dnf を使う:\n%s", got)
	}
}

// mustContain は、s が parts をすべて含むかを確かめる。
func mustContain(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Errorf("%q がない:\n%s", p, s)
		}
	}
}

func TestToolsContainerfile_アーカイブは照合してbinを取り出しusr_local_binに置く(t *testing.T) {
	got := ToolsContainerfile(nil, []config.Tool{{
		Name: "omc", Bin: "omc_dir/omc",
		AMD64: &config.Download{URL: "https://e.com/omc_x86_64.tar.gz", SHA256: testSHA},
		ARM64: &config.Download{URL: "https://e.com/omc_arm64.tar.bz2", SHA256: strings.Repeat("a", 64)},
	}})
	mustContain(t, got,
		"amd64) url='https://e.com/omc_x86_64.tar.gz'; sha="+testSHA+"; x=z ;;",
		"arm64) url='https://e.com/omc_arm64.tar.bz2'; sha="+strings.Repeat("a", 64)+"; x=j ;;",
		`curl -sSLf -o "$d/dl" "$url"`,
		`echo "$sha  $d/dl" | sha256sum -c -`,
		`tar -x"$x"f "$d/dl" -C "$d" 'omc_dir/omc'`,
		`install -m 755 "$d/omc_dir/omc" /usr/local/bin/omc`,
	)
}

func TestToolsContainerfile_単体のバイナリは照合してそのままusr_local_binに置く(t *testing.T) {
	got := ToolsContainerfile(nil, []config.Tool{{
		Name: "yq", AMD64: &config.Download{URL: "https://e.com/yq_linux_amd64", SHA256: testSHA},
	}})
	mustContain(t, got,
		"amd64) url='https://e.com/yq_linux_amd64'; sha="+testSHA+" ;;",
		`echo "$sha  $d/dl" | sha256sum -c -`,
		`install -m 755 "$d/dl" /usr/local/bin/yq`,
	)
	if strings.Contains(got, "tar ") {
		t.Errorf("単体のバイナリなのに tar で取り出す:\n%s", got)
	}
}

func TestToolsContainerfile_アーキテクチャのダウンロードが無ければツールの名前とアーキテクチャを言って止める(t *testing.T) {
	got := ToolsContainerfile(nil, []config.Tool{{Name: "yq", AMD64: &config.Download{URL: "https://e.com/yq", SHA256: testSHA}}})
	mustContain(t, got, `*) echo "moatly: tool yq has no download for $arch (add it to the profile)" >&2; exit 1 ;;`)
}

func TestToolsContainerfile_rootで入れ最後にagentのユーザーに戻す(t *testing.T) {
	got := ToolsContainerfile([]string{"nmap"}, nil)
	if !strings.HasPrefix(got, "ARG BASE\nFROM ${BASE}\nUSER root\n") || !strings.HasSuffix(got, "\nUSER agent\n") {
		t.Errorf("USER root で始まり USER agent で終わらない:\n%s", got)
	}
}

func TestProfileImageHash_土台とpackagesとtoolsとcontainerfileの中身で決まる(t *testing.T) {
	yq := []config.Tool{{Name: "yq", AMD64: &config.Download{URL: "https://e.com/yq", SHA256: testSHA}}}
	base := ProfileLayers{Packages: []string{"nmap"}, Tools: yq, Containerfiles: []Containerfile{{Path: "/p/Containerfile", Data: []byte("ARG BASE\nFROM ${BASE}\n")}}}
	h := base.Hash("base1")
	if h != base.Hash("base1") {
		t.Error("同じ入力でハッシュが違う")
	}
	other := []config.Tool{{Name: "yq", AMD64: &config.Download{URL: "https://e.com/yq2", SHA256: testSHA}}}
	for name, got := range map[string]string{
		"土台":            base.Hash("base2"),
		"packages":      ProfileLayers{Packages: []string{"strace"}, Tools: yq, Containerfiles: base.Containerfiles}.Hash("base1"),
		"tools":         ProfileLayers{Packages: base.Packages, Tools: other, Containerfiles: base.Containerfiles}.Hash("base1"),
		"containerfile": ProfileLayers{Packages: base.Packages, Tools: yq, Containerfiles: []Containerfile{{Path: "/p/Containerfile", Data: []byte("ARG BASE\nFROM ${BASE}\nRUN true\n")}}}.Hash("base1"),
	} {
		if got == h {
			t.Errorf("%s が違うのにハッシュが同じ", name)
		}
	}
}

func TestProfileImage_足すものが無ければ土台のイメージをそのまま使い何も作らない(t *testing.T) {
	f := newFake()
	e := Ensurer{RT: runtime.Podman{}, Eng: f}
	got, err := e.ProfileImage(ProfileLayers{}, "base1")
	if err != nil || got != AgentImage {
		t.Errorf("ProfileImage() = %q, %v, want %q", got, err, AgentImage)
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %q, want なし", f.calls)
	}
}

func TestProfileImage_packagesとtoolsがあれば土台をBASEに渡して層を作りハッシュのタグとラベルを付ける(t *testing.T) {
	l := ProfileLayers{Packages: []string{"nmap"}}
	h := l.Hash("base1")
	f := newFake()
	f.fails["image inspect"] = true
	e := Ensurer{RT: runtime.Podman{}, Eng: f}
	got, err := e.ProfileImage(l, "base1")
	if want := AgentImage + ":" + h; err != nil || got != want {
		t.Errorf("ProfileImage() = %q, %v, want %q", got, err, want)
	}
	if !f.called("build -t " + AgentImage + ":" + h + " --label moatly.hash=" + h + " --build-arg BASE=" + AgentImage + " -f ") {
		t.Errorf("calls = %q, want BASE とラベル付きの build", f.calls)
	}
}

func TestProfileImage_同じハッシュのラベルのイメージがあれば作らない(t *testing.T) {
	l := ProfileLayers{Packages: []string{"nmap"}}
	h := l.Hash("base1")
	f := newFake()
	f.replies["image inspect --format {{index .Labels \"moatly.hash\"}} "+AgentImage+":"+h] = h + "\n"
	e := Ensurer{RT: runtime.Podman{}, Eng: f}
	if got, err := e.ProfileImage(l, "base1"); err != nil || got != AgentImage+":"+h {
		t.Errorf("ProfileImage() = %q, %v", got, err)
	}
	if f.called("build") {
		t.Errorf("calls = %q, want 作らない", f.calls)
	}
}

func TestProfileImage_containerfileはtoolsの層のあとにプロファイルの順で重ねBASEに直前のイメージを渡す(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	l := ProfileLayers{Packages: []string{"nmap"}, Containerfiles: []Containerfile{
		{Path: a + "/Containerfile", Data: []byte("ARG BASE\nFROM ${BASE}\nRUN echo a\n")},
		{Path: b + "/Containerfile", Data: []byte("ARG BASE\nFROM ${BASE}\nRUN echo b\n")},
	}}
	h := l.Hash("base1")
	f := newFake()
	f.fails["image inspect"] = true
	e := Ensurer{RT: runtime.Podman{}, Eng: f}
	if got, err := e.ProfileImage(l, "base1"); err != nil || got != AgentImage+":"+h {
		t.Fatalf("ProfileImage() = %q, %v", got, err)
	}
	var builds []string
	for _, c := range f.calls {
		if c[0] == "build" {
			// -f の一時のファイルは毎回変わるので、タグ・ラベル・BASE とコンテキストだけを見る
			builds = append(builds, strings.Join(c[1:len(c)-3], " ")+" "+c[len(c)-1])
		}
	}
	tmpCtx := "" // tools の層のコンテキストは一時のフォルダ
	if len(builds) == 3 {
		tmpCtx = builds[0][strings.LastIndex(builds[0], " ")+1:]
	}
	want := []string{
		"-t " + AgentImage + ":" + h + "-1 --build-arg BASE=" + AgentImage + " " + tmpCtx,
		"-t " + AgentImage + ":" + h + "-2 --build-arg BASE=" + AgentImage + ":" + h + "-1 " + a,
		"-t " + AgentImage + ":" + h + " --label moatly.hash=" + h + " --build-arg BASE=" + AgentImage + ":" + h + "-2 " + b,
	}
	if !slices.Equal(builds, want) {
		t.Errorf("builds =\n%s\nwant\n%s", strings.Join(builds, "\n"), strings.Join(want, "\n"))
	}
}

func TestProfileImage_containerfileがARG_BASEとFROM_BASEで始まらなければファイルの場所を言って止める(t *testing.T) {
	for data, ok := range map[string]bool{
		"ARG BASE\nFROM ${BASE}\nRUN true\n":                        true,
		"# syntax=x\n\n# comment\nARG BASE\nFROM $BASE\nRUN true\n": true,
		"FROM fedora\nRUN true\n":                                   false,
		"ARG BASE\nFROM fedora\n":                                   false,
		"ARG BASE=x\nFROM ${BASE}\n":                                false,
		"":                                                          false,
	} {
		f := newFake()
		f.fails["image inspect"] = true
		e := Ensurer{RT: runtime.Podman{}, Eng: f}
		l := ProfileLayers{Containerfiles: []Containerfile{{Path: "/p/x/Containerfile", Data: []byte(data)}}}
		_, err := e.ProfileImage(l, "base1")
		if ok != (err == nil) || (err != nil && (!strings.Contains(err.Error(), "/p/x/Containerfile") || f.called("build"))) {
			t.Errorf("%q: error = %v, builds = %v", data, err, f.called("build"))
		}
	}
}

func TestProfileImage_途中のイメージのタグは作り終えたら外す(t *testing.T) {
	l := ProfileLayers{Packages: []string{"nmap"}, Containerfiles: []Containerfile{{Path: t.TempDir() + "/Containerfile", Data: []byte("ARG BASE\nFROM ${BASE}\n")}}}
	h := l.Hash("base1")
	f := newFake()
	f.fails["image inspect"] = true
	e := Ensurer{RT: runtime.Podman{}, Eng: f}
	if _, err := e.ProfileImage(l, "base1"); err != nil {
		t.Fatal(err)
	}
	if !f.called("image rm " + AgentImage + ":" + h + "-1") {
		t.Errorf("calls = %q, want 途中のタグを外す", f.calls)
	}
	if f.called("image rm "+AgentImage+":"+h+" ") || slices.ContainsFunc(f.calls, func(c []string) bool {
		return slices.Equal(c, []string{"image", "rm", AgentImage + ":" + h})
	}) {
		t.Errorf("calls = %q, 最後のイメージまで外した", f.calls)
	}
}

func TestProfileImage_作るときはプロファイルのツールを入れることを先に1行出す(t *testing.T) {
	l := ProfileLayers{Packages: []string{"nmap"}}
	f := newFake()
	f.fails["image inspect"] = true
	var out strings.Builder
	e := Ensurer{RT: runtime.Podman{}, Eng: f, Stderr: &out}
	if _, err := e.ProfileImage(l, "base1"); err != nil {
		t.Fatal(err)
	}
	want := "Building image " + AgentImage + ":" + l.Hash("base1") + " with the tools from your profiles (downloads happen only now, outside the sandbox)…\n"
	if out.String() != want {
		t.Errorf("出力 = %q, want %q", out.String(), want)
	}
}

func TestRun_プロファイルのツールを重ねたイメージでエージェントを起動する(t *testing.T) {
	h := newTestHost(t)
	h.writeProfile("tools", "packages: [nmap]\ncontainerfile: extra/Containerfile\n")
	cf := []byte("ARG BASE\nFROM ${BASE}\nRUN true\n")
	cfPath := filepath.Join(h.home, ".config", "moatly", "profiles", "extra", "Containerfile")
	if err := os.MkdirAll(filepath.Dir(cfPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfPath, cf, 0o600); err != nil {
		t.Fatal(err)
	}
	base, _ := DefinitionHash(h.host().Defs, "agent")
	want := AgentImage + ":" + ProfileLayers{Packages: []string{"nmap"}, Containerfiles: []Containerfile{{Path: cfPath, Data: cf}}}.Hash(base)
	args := h.mustRun(Options{Profiles: []string{"tools"}})
	if !slices.Equal(args[len(args)-3:], []string{want, "goose", "session"}) {
		t.Errorf("exec = %q, want イメージ %s", args, want)
	}
}

func TestRun_エージェントのコンテナにuser_1000_1000を必ず渡す(t *testing.T) {
	h := newTestHost(t)
	if args := h.mustRun(Options{Shell: true}); !hasArgPair(args, "--user", "1000:1000") {
		t.Errorf("exec = %q, want --user 1000:1000", args)
	}
}

func TestRun_プロファイルのcontainerfileが無ければその場所を言って止める(t *testing.T) {
	h := newTestHost(t)
	h.writeProfile("tools", "containerfile: missing/Containerfile\n")
	err := h.run(Options{Profiles: []string{"tools"}})
	if err == nil || !strings.Contains(err.Error(), filepath.Join("profiles", "missing", "Containerfile")) {
		t.Errorf("error = %v, want containerfile の場所を含むエラー", err)
	}
}

func TestProfileImage_重ねたイメージにプロファイルの名前のラベルを付けハッシュには入れない(t *testing.T) {
	l := ProfileLayers{Packages: []string{"nmap"}, Profiles: []string{"redhat", "net"}}
	h := l.Hash("base1")
	if h != (ProfileLayers{Packages: []string{"nmap"}}).Hash("base1") {
		t.Errorf("プロファイルの名前でハッシュが変わった")
	}
	f := newFake()
	f.fails["image inspect"] = true
	if _, err := (Ensurer{RT: runtime.Podman{}, Eng: f}).ProfileImage(l, "base1"); err != nil {
		t.Fatal(err)
	}
	if !f.called("build -t "+AgentImage+":"+h) || !slices.ContainsFunc(f.calls, func(c []string) bool { return slices.Contains(c, ProfilesLabel+"=redhat,net") }) {
		t.Errorf("calls = %q, want --label %s=redhat,net", f.calls, ProfilesLabel)
	}
}

func TestRun_有効なプロファイルの名前を重ねたイメージのラベルに付ける(t *testing.T) {
	h := newTestHost(t)
	h.writeProfile("redhat", "packages: [nmap]\n")
	h.mustRun(Options{Profiles: []string{"redhat"}})
	if !slices.ContainsFunc(h.fake.calls, func(c []string) bool { return c[0] == "build" && slices.Contains(c, ProfilesLabel+"=redhat") }) {
		t.Errorf("calls = %q, want --label %s=redhat", h.fake.calls, ProfilesLabel)
	}
}
