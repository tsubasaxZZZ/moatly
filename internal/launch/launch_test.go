package launch

// テストリスト（Run: 部品をつないで、柵の中でエージェントを起動する。ランタイムは偽物）
//   [x] 最後にランタイムを exec し、作業フォルダを /work に読み取り専用でマウントし、エージェントの命令を渡す
//   [x] --rw（または設定の workdir: rw）なら /work に書ける
//   [x] 作業フォルダはシンボリックリンクを解決した実体のパスでマウントする
//   [x] --rw で作業フォルダの直下に .git（フォルダ・ファイル）があれば、/work/.git に読み取り専用で重ねる
//   [x] --rw で .git がシンボリックリンクなら、理由と直し方を示して止め、エージェントを起動しない
//   [x] --out なら、そのフォルダ（実体のパス）を /out に書き込める形でマウントする。相対パスは作業フォルダから
//   [x] --out のフォルダが無ければ、mkdir の案内付きで止める（作らない）。フォルダでなければ止める
//   [x] --out が作業フォルダと重なれば、理由と直し方を示して止める
//   [x] --out がホームなど広すぎる・moatly の置き場所と重なれば止める（リンクから入っても）
//   [x] --out の直下に .git があれば /out/.git に読み取り専用で重ねる。シンボリックリンクなら --out 向けの案内で止める
//   [x] ホームで起動したら、常に止める。案内は「プロジェクトのフォルダで動かす」だけで --force は出さない（設定・データの置き場所をホームの外に置いたときも）
//   [x] 作業フォルダが設定の置き場所（~/.config/moatly・XDG_CONFIG_HOME・MOATLY_CONFIG のフォルダ）やデータの置き場所（~/.local/share/moatly・XDG_DATA_HOME）と同じ・中・親なら止める。リンクから入っても、置き場所がリンクの先でも
//   [x] ホームを指すシンボリックリンクのフォルダでも止める
//   [x] 会話の履歴（state）と設定（読み取り専用）をマウントする。同じフォルダなら同じ場所
//   → ツールの状態（~/.omc など）のマウントは、プロファイルの state に移した（state_test.go）
//   [x] エージェントの環境変数にプロキシの変数が入る
//   [x] --shell なら bash、--shell -c なら bash -c '<cmd>'
//   [x] エージェントの名前とその引数を渡せる（引数は定義の命令のあとに足す）
//   [x] プロファイルの egress だけを proxy の許可リスト（MOATLY_EGRESS）にする。なければ空
//   [x] proxy に internal のサブネットを渡す
//   [x] LLM の後ろの中継に宛先（ホストへの名前・Host ヘッダー・mode）と model を渡す。capability は足さない
//   [x] LLM に届かなければ、openai とみなさずに止める（2026-12-06 に変えた。前は警告を出して openai とみなした）
//   [x] イメージを作るときは、その案内を標準エラーに出す
//   [x] API キーのフォルダ（<置き場所>/llm）を後ろの中継にだけ読み取り専用でマウントする。エージェント・proxy・前の中継には渡らない
//   [x] キーがまだ無くても、フォルダ（0700）を作ってマウントする（起動のあとに moatly login llm で置いたキーも見える）
//   [x] キーのフォルダがシンボリックリンクなら止める（リンクの先をマウントしない）
//   [x] API キーのファイルの権限が広ければ、chmod の案内付きで止める
//   [x] 外の LLM が承認されていなければ止める
//   [x] llm.ca_file なら、CA を置いたフォルダを後ろの中継にだけ読み取り専用でマウントし、LLM_CA_FILE を渡す（エージェント・proxy・前の中継には渡さない。警告は出さない）
//   [x] llm.ca_file のファイルが無ければ、何も作らずに止まる
//   [x] 証明書を確かめないときの警告の 2 行目は、経路に割り込める相手（偽の DNS の応答・途中の機械）が受け取れる、と言う
//   [x] llm.insecure_skip_verify なら、証明書を確かめないことを標準エラーに警告し、後ろの中継に LLM_INSECURE_SKIP_VERIFY=1 を渡す
//   [x] ランタイムにつながらなければ、次にやること（podman machine start）を示して止める
//   [x] 設定の runtime が podman・docker 以外なら止める
//   [x] ローカルの rootless の Podman（podman info が Rootless=true・ServiceIsRemote=false）なら、エージェントにだけ keep-id を付ける（中継には付けない）
//   [x] rootful・リモート（Mac の Podman machine）なら keep-id を付けない
//   [x] Docker なら podman info を見ず、keep-id を付けない

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/runtime"
	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// testHost は、一時のフォルダと偽物のランタイムで Run を動かすための準備。
type testHost struct {
	t         *testing.T
	home      string
	work      string
	env       map[string]string
	fake      *fakeEngine
	execArgs  []string
	ollama    bool
	ollamaErr error
	stderr    strings.Builder
	exitCode  int       // エージェント（ランタイムの子のプロセス）の終了コード
	onExec    func()    // エージェントが動いているあいだに確かめること
	now       time.Time // Host.Now が返す時刻
}

func newTestHost(t *testing.T) *testHost {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &testHost{t: t, home: filepath.Join(root, "home"), env: map[string]string{}, fake: newFake(), ollama: true, now: day0}
	h.work = filepath.Join(h.home, "cases", "case1")
	if err := os.MkdirAll(h.work, 0o755); err != nil {
		t.Fatal(err)
	}
	h.fake.replies["network inspect"] = "true 10.89.0.0/24"
	return h
}

func (h *testHost) writeConfig(yaml string) {
	h.t.Helper()
	p := filepath.Join(h.home, ".config", "moatly", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *testHost) writeProfile(name, yaml string) {
	h.t.Helper()
	p := filepath.Join(h.home, ".config", "moatly", "profiles", name+".yaml")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *testHost) host() Host {
	return Host{
		Getenv:  func(k string) string { return h.env[k] },
		Home:    h.home,
		WorkDir: h.work,
		Find: func(name string) (runtime.Found, error) {
			if name != "" && name != "podman" {
				return runtime.Found{}, runtime.ErrRuntimeNotFound
			}
			return runtime.Found{Name: "podman", Path: "/opt/podman/bin/podman", Runtime: runtime.Podman{}}, nil
		},
		Engine: func(runtime.Found) Engine { return h.fake },
		Exec: func(path string, args []string) (int, error) {
			h.execArgs = append([]string{path}, args...)
			if h.onExec != nil {
				h.onExec()
			}
			return h.exitCode, nil
		},
		IsOllama: func(string, LLMTLS) (bool, error) { return h.ollama, h.ollamaErr },
		Defs: fstest.MapFS{
			"agent/Containerfile": {Data: []byte("FROM fedora")},
			"proxy/Containerfile": {Data: []byte("FROM alpine")},
			"llm/Containerfile":   {Data: []byte("FROM nginx")},
		},
		Stderr: &h.stderr,
		Now:    func() time.Time { return h.now },
	}
}

func (h *testHost) run(opts Options) error { return Run(opts, h.host()) }

func (h *testHost) mustRun(opts Options) []string {
	h.t.Helper()
	if err := h.run(opts); err != nil {
		h.t.Fatalf("Run() error = %v", err)
	}
	if h.execArgs == nil {
		h.t.Fatal("exec されなかった")
	}
	return h.execArgs
}

// serviceRun は、出口のコンテナ name を起動した run の引数。
func (h *testHost) serviceRun(name string) []string {
	for _, c := range h.fake.calls {
		if len(c) > 1 && c[0] == "run" && c[1] == "-d" && hasArgPair(c, "--name", name) {
			return c
		}
	}
	h.t.Fatalf("%s を起動していない: %q", name, h.fake.calls)
	return nil
}

// withoutRelabel は、--mount の値から SELinux のラベルの付け直しの指定を除く（それは runtime のテストで確かめる）。
func withoutRelabel(v string) string { return strings.TrimSuffix(v, ",relabel=shared") }

// hasArgPair は args の中に flag と value が並んでいるか。--mount の値はラベルの付け直しの指定を除いて比べる。
func hasArgPair(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && (args[i+1] == value || flag == "--mount" && withoutRelabel(args[i+1]) == value) {
			return true
		}
	}
	return false
}

func TestRun_作業フォルダを読み取り専用でworkにマウントしエージェントの命令でexecする(t *testing.T) {
	h := newTestHost(t)
	args := h.mustRun(Options{})
	if args[0] != "/opt/podman/bin/podman" || args[1] != "run" {
		t.Errorf("exec = %q, want podman run", args)
	}
	if !hasArgPair(args, "--mount", "type=bind,src="+h.work+",dst=/work,readonly") {
		t.Errorf("exec = %q, want /work の読み取り専用のマウント", args)
	}
	if !slices.Equal(args[len(args)-3:], []string{AgentImage, "goose", "session"}) {
		t.Errorf("exec = %q, want 最後が イメージ goose session", args)
	}
}

func TestRun_rwなら作業フォルダに書ける(t *testing.T) {
	h := newTestHost(t)
	if args := h.mustRun(Options{RW: true}); !hasArgPair(args, "--mount", "type=bind,src="+h.work+",dst=/work") {
		t.Errorf("exec = %q, want 書けるマウント", args)
	}
	h = newTestHost(t)
	h.writeConfig("workdir: rw\n")
	if args := h.mustRun(Options{}); !hasArgPair(args, "--mount", "type=bind,src="+h.work+",dst=/work") {
		t.Errorf("exec = %q, want 設定の workdir: rw で書けるマウント", args)
	}
}

func TestRun_rwで作業フォルダにgitがあれば読み取り専用で重ねる(t *testing.T) {
	for name, create := range map[string]func(p string) error{
		"フォルダ": func(p string) error { return os.Mkdir(p, 0o700) },
		"ファイル": func(p string) error { return os.WriteFile(p, []byte("gitdir: /elsewhere\n"), 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newTestHost(t)
			if err := create(filepath.Join(h.work, ".git")); err != nil {
				t.Fatal(err)
			}
			args := h.mustRun(Options{RW: true})
			if !hasArgPair(args, "--mount", "type=bind,src="+filepath.Join(h.work, ".git")+",dst=/work/.git,readonly") {
				t.Errorf("exec = %q, want /work/.git の読み取り専用のマウント", args)
			}
		})
	}
}

func TestRun_rwでgitがシンボリックリンクなら理由と直し方を示して止まる(t *testing.T) {
	h := newTestHost(t)
	if err := os.Symlink(filepath.Join(h.home, "elsewhere"), filepath.Join(h.work, ".git")); err != nil {
		t.Fatal(err)
	}
	err := h.run(Options{RW: true})
	if !errors.Is(err, sandbox.ErrGitNotPlain) {
		t.Fatalf("Run() error = %v, want ErrGitNotPlain", err)
	}
	for _, want := range []string{"symbolic link", "without --rw"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want %q を含む", err, want)
		}
	}
	if h.execArgs != nil {
		t.Errorf("exec = %q, want エージェントを起動しない", h.execArgs)
	}
}

func TestRun_作業フォルダはシンボリックリンクを解決した実体のパスでマウントする(t *testing.T) {
	h := newTestHost(t)
	link := filepath.Join(filepath.Dir(h.home), "link")
	if err := os.Symlink(h.work, link); err != nil {
		t.Fatal(err)
	}
	real := h.work
	h.work = link
	if args := h.mustRun(Options{}); !hasArgPair(args, "--mount", "type=bind,src="+real+",dst=/work,readonly") {
		t.Errorf("exec = %q, want 実体のパス %s", args, real)
	}
}

func TestRun_ホームで起動したら常に止まり案内にforceは無い(t *testing.T) {
	h := newTestHost(t)
	h.work = h.home
	// 既定の置き場所（~/.config/moatly など）はホームの中にあり、重なると別の理由で止まる。ここではホームの外に置く
	outside := filepath.Dir(h.home)
	h.env["XDG_CONFIG_HOME"] = filepath.Join(outside, "xdg-config")
	h.env["XDG_DATA_HOME"] = filepath.Join(outside, "xdg-data")
	err := h.run(Options{})
	if err == nil || !strings.Contains(err.Error(), "run it in a project folder") || strings.Contains(err.Error(), "--force") {
		t.Errorf("Run() error = %v, want プロジェクトのフォルダの案内（--force なし）", err)
	}
	if h.execArgs != nil {
		t.Error("止まらずに exec した")
	}
}

func TestRun_ホームを指すシンボリックリンクのフォルダでも止まる(t *testing.T) {
	h := newTestHost(t)
	link := filepath.Join(filepath.Dir(h.home), "homelink")
	if err := os.Symlink(h.home, link); err != nil {
		t.Fatal(err)
	}
	h.work = link
	if err := h.run(Options{}); err == nil {
		t.Error("Run() error = nil, want 止まる")
	}
}

func TestRun_会話の履歴と設定をマウントし同じフォルダなら同じ場所(t *testing.T) {
	h := newTestHost(t)
	first := h.mustRun(Options{})
	stateMount := func(args []string) string {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--mount" && strings.HasSuffix(withoutRelabel(args[i+1]), ",dst=/home/agent/.local/share/goose") {
				return withoutRelabel(args[i+1])
			}
		}
		return ""
	}
	if stateMount(first) == "" {
		t.Fatalf("exec = %q, want 履歴のマウント", first)
	}
	if !strings.Contains(stateMount(first), filepath.Join(h.home, ".local", "share", "moatly", "sessions")) {
		t.Errorf("履歴のマウント = %q, want ~/.local/share/moatly/sessions の下", stateMount(first))
	}
	hasConfig := false
	for _, a := range first {
		if strings.HasSuffix(withoutRelabel(a), ",dst=/home/agent/.config/goose/config.yaml,readonly") {
			hasConfig = true
		}
	}
	if !hasConfig {
		t.Errorf("exec = %q, want 設定の読み取り専用のマウント", first)
	}
	h.execArgs = nil
	if second := h.mustRun(Options{}); stateMount(second) != stateMount(first) {
		t.Errorf("2 回目の履歴 = %q, want %q", stateMount(second), stateMount(first))
	}
}

func TestRun_エージェントにプロキシの変数を渡す(t *testing.T) {
	h := newTestHost(t)
	args := h.mustRun(Options{})
	if !hasArgPair(args, "-e", "HTTPS_PROXY=http://moatly-proxy:8888") || !hasArgPair(args, "-e", "NO_PROXY=moatly-llm,localhost,127.0.0.1") {
		t.Errorf("exec = %q, want プロキシの変数", args)
	}
}

func TestRun_shellならbashでshell_cならbash_c(t *testing.T) {
	h := newTestHost(t)
	args := h.mustRun(Options{Shell: true})
	if args[len(args)-1] != "bash" || args[len(args)-2] != AgentImage {
		t.Errorf("exec = %q, want イメージ bash", args)
	}
	h.execArgs = nil
	args = h.mustRun(Options{Shell: true, HasCommand: true, ShellCommand: "echo hi"})
	if !slices.Equal(args[len(args)-4:], []string{AgentImage, "bash", "-c", "echo hi"}) {
		t.Errorf("exec = %q, want イメージ bash -c 'echo hi'", args)
	}
}

func TestRun_エージェントの引数は定義の命令のあとに足す(t *testing.T) {
	h := newTestHost(t)
	args := h.mustRun(Options{Agent: "goose", AgentArgs: []string{"--resume"}})
	if !slices.Equal(args[len(args)-4:], []string{AgentImage, "goose", "session", "--resume"}) {
		t.Errorf("exec = %q", args)
	}
	if err := h.run(Options{Agent: "nope"}); err == nil || !strings.Contains(err.Error(), "goose") {
		t.Errorf("知らないエージェント: error = %v, want 使える名前の一覧", err)
	}
}

func TestRun_プロファイルのegressだけをproxyの許可リストにする(t *testing.T) {
	h := newTestHost(t)
	h.mustRun(Options{})
	if p := h.serviceRun(ProxyContainer(testSet())); !hasArgPair(p, "-e", "MOATLY_EGRESS=") || !hasArgPair(p, "-e", "ALLOW_SUBNET=10.89.0.0/24") {
		t.Errorf("proxy = %q, want 空の許可リストと internal のサブネット", p)
	}
	h = newTestHost(t)
	h.writeProfile("docs", "egress: [docs.redhat.com:443]\n")
	h.mustRun(Options{Profiles: []string{"docs"}})
	if p := h.serviceRun(ProxyContainer(testSet("docs.redhat.com:443"))); !hasArgPair(p, "-e", "MOATLY_EGRESS=docs.redhat.com:443") {
		t.Errorf("proxy = %q, want MOATLY_EGRESS=docs.redhat.com:443", p)
	}
}

func TestRun_LLMの中継に宛先を渡す(t *testing.T) {
	h := newTestHost(t)
	h.mustRun(Options{})
	llm := h.serviceRun(RelayBackContainer(testRelay.Hash()))
	for _, want := range []string{"LLM_MODE=ollama", "LLM_UPSTREAM=http://host.containers.internal:11434", "LLM_HOST_HEADER=localhost:11434", "LLM_PREFIX=/v1", "LLM_MODEL=qwen3-coder:30b"} {
		if !hasArgPair(llm, "-e", want) {
			t.Errorf("llm = %q, want -e %s", llm, want)
		}
	}
	// Go の中継は利用者を切り替えないので、capability を 1 つも足さない
	if slices.Contains(llm, "--cap-add") {
		t.Errorf("llm = %q, want --cap-add なし", llm)
	}
}

func TestRun_LLMに届かなければopenaiとみなさずに止めてエージェントを起動しない(t *testing.T) {
	h := newTestHost(t)
	h.ollama, h.ollamaErr = false, errors.New("connection refused")
	err := h.run(Options{})
	if err == nil || !strings.Contains(err.Error(), "cannot reach http://localhost:11434") {
		t.Errorf("Run = %v, want cannot reach", err)
	}
	if h.execArgs != nil {
		t.Errorf("エージェントを起動した: %v", h.execArgs)
	}
}

func TestRun_イメージを作るときはその案内を標準エラーに出す(t *testing.T) {
	h := newTestHost(t)
	h.fake.fails["image inspect"] = true
	h.mustRun(Options{})
	want := "Building image localhost/moatly-agent "
	if !strings.Contains(h.stderr.String(), want) {
		t.Errorf("stderr = %q, want %q", h.stderr.String(), want)
	}
}

func TestRun_APIキーのフォルダを後ろの中継にだけ読み取り専用でマウントする(t *testing.T) {
	h := newTestHost(t)
	key := filepath.Join(h.home, ".local", "share", "moatly", "llm", "key")
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("sk-test"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := h.mustRun(Options{})
	want := "type=bind,src=" + filepath.Dir(key) + ",dst=/run/secrets/llm,readonly"
	if relay := h.serviceRun(RelayBackContainer(testRelay.Hash())); !hasArgPair(relay, "--mount", want) {
		t.Errorf("llm = %q, want %s", relay, want)
	}
	for _, a := range append(append(args, h.serviceRun(ProxyContainer(testSet()))...), h.serviceRun(RelayContainer(testRelay.Hash()))...) {
		if strings.Contains(a, "/run/secrets") || strings.Contains(a, filepath.Dir(key)) || strings.Contains(a, "sk-test") {
			t.Errorf("エージェント・proxy・前の中継にキーが渡った: %q", a)
		}
	}
}

func TestRun_キーがまだ無くてもキーのフォルダを0700で作ってマウントする(t *testing.T) {
	h := newTestHost(t)
	dir := filepath.Join(h.home, ".local", "share", "moatly", "llm")
	h.mustRun(Options{})
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("Lstat(%s) = %v, %v, want 0700 のフォルダ", dir, fi, err)
	}
	if back := h.serviceRun(RelayBackContainer(testRelay.Hash())); !hasArgPair(back, "--mount", "type=bind,src="+dir+",dst=/run/secrets/llm,readonly") {
		t.Errorf("back = %q, want キーのフォルダのマウント", back)
	}
}

func TestRun_キーのフォルダがシンボリックリンクなら止めてエージェントを起動しない(t *testing.T) {
	h := newTestHost(t)
	target := filepath.Join(h.home, "elsewhere")
	data := filepath.Join(h.home, ".local", "share", "moatly")
	for _, d := range []string{target, data} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(target, filepath.Join(data, "llm")); err != nil {
		t.Fatal(err)
	}
	err := h.run(Options{})
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("Run() error = %v, want symbolic link で止まる", err)
	}
	if h.execArgs != nil || h.fake.called("run -d") {
		t.Errorf("起動した: exec %v", h.execArgs)
	}
}

func TestRun_APIキーのファイルの権限が広ければchmodの案内付きで止まる(t *testing.T) {
	h := newTestHost(t)
	key := filepath.Join(h.home, ".local", "share", "moatly", "llm", "key")
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("sk-test"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.run(Options{}); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("Run() error = %v, want chmod 600 の案内", err)
	}
}

func TestRun_外のLLMが承認されていなければ止まる(t *testing.T) {
	h := newTestHost(t)
	h.writeConfig("llm:\n  url: https://api.example.com/v1\n")
	if err := h.run(Options{}); !errors.Is(err, config.ErrRemoteNotApproved) {
		t.Errorf("Run() error = %v, want ErrRemoteNotApproved", err)
	}
}

func TestRun_insecure_skip_verifyなら警告を出し後ろの中継に伝える(t *testing.T) {
	h := newTestHost(t)
	h.ollama = false
	h.writeConfig("llm:\n  url: https://llm.example.com/v1\n  remote_approved: https://llm.example.com/v1\n  insecure_skip_verify: true\n")
	h.mustRun(Options{})
	want := "WARNING: not verifying the TLS certificate of https://llm.example.com/v1"
	if !strings.Contains(h.stderr.String(), want) {
		t.Errorf("stderr = %q, want %q", h.stderr.String(), want)
	}
	relay := Relay{Mode: "openai", Upstream: "https://llm.example.com:443", HostHeader: "llm.example.com", Prefix: "/v1", Model: "qwen3-coder:30b", InsecureSkipVerify: true}
	if llm := h.serviceRun(RelayBackContainer(relay.Hash())); !hasArgPair(llm, "-e", "LLM_INSECURE_SKIP_VERIFY=1") {
		t.Errorf("llm = %q, want -e LLM_INSECURE_SKIP_VERIFY=1", llm)
	}
}

func TestRun_ランタイムにつながらなければpodman_machine_startを案内する(t *testing.T) {
	h := newTestHost(t)
	h.fake.fails["version"] = true
	err := h.run(Options{})
	if err == nil || !strings.Contains(err.Error(), "podman machine start") {
		t.Errorf("Run() error = %v, want podman machine start の案内", err)
	}
}

func TestRun_runtimeがpodmanとdocker以外なら止まる(t *testing.T) {
	h := newTestHost(t)
	h.writeConfig("runtime: apple\n")
	err := h.run(Options{})
	if err == nil || !strings.Contains(err.Error(), "podman") {
		t.Errorf("Run() error = %v, want podman か docker を使う案内", err)
	}
}

func TestRun_作業フォルダがmoatlyの置き場所と重なれば止まる(t *testing.T) {
	cases := map[string]func(h *testHost) string{
		"ホーム（既定の置き場所を含む）": func(h *testHost) string { return h.home },
		"~/.config/moatly": func(h *testHost) string { return filepath.Join(h.home, ".config", "moatly") },
		"~/.config":        func(h *testHost) string { return filepath.Join(h.home, ".config") },
		"~/.local/share/moatly/sessions": func(h *testHost) string {
			return filepath.Join(h.home, ".local", "share", "moatly", "sessions")
		},
		"MOATLY_CONFIG のフォルダ": func(h *testHost) string {
			d := filepath.Join(h.home, "cases", "conf")
			h.env["MOATLY_CONFIG"] = filepath.Join(d, "config.yaml")
			return d
		},
		"XDG_DATA_HOME の親": func(h *testHost) string {
			h.env["XDG_DATA_HOME"] = filepath.Join(h.home, "cases", "data")
			return filepath.Join(h.home, "cases")
		},
		"置き場所を指すリンク": func(h *testHost) string {
			link := filepath.Join(h.home, "cases", "link")
			if err := os.Symlink(filepath.Join(h.home, ".config", "moatly"), link); err != nil {
				h.t.Fatal(err)
			}
			return link
		},
		"リンクの先にある XDG_DATA_HOME": func(h *testHost) string {
			real := filepath.Join(h.home, "cases", "realdata")
			if err := os.MkdirAll(real, 0o700); err != nil {
				h.t.Fatal(err)
			}
			link := filepath.Join(filepath.Dir(h.home), "datalink")
			if err := os.Symlink(real, link); err != nil {
				h.t.Fatal(err)
			}
			h.env["XDG_DATA_HOME"] = link
			return real
		},
	}
	for name, setup := range cases {
		h := newTestHost(t)
		h.writeConfig("")
		h.work = setup(h)
		if err := os.MkdirAll(h.work, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, rw := range []bool{false, true} {
			err := h.run(Options{RW: rw})
			if err == nil || !strings.Contains(err.Error(), "moatly") || strings.Contains(err.Error(), "--force") {
				t.Errorf("%s (rw=%v): Run() error = %v, want 置き場所と重なるエラー（--force の案内なし）", name, rw, err)
			}
			if h.execArgs != nil {
				t.Errorf("%s: 止まらずに exec した", name)
			}
		}
	}
}

func TestRun_ca_fileならCAのフォルダを後ろの中継にだけマウントしLLM_CA_FILEを渡す(t *testing.T) {
	h := newTestHost(t)
	h.ollama = false
	ca := testCA(t, "corp")
	caFile := filepath.Join(h.home, ".config", "moatly", "corp-ca.pem")
	h.writeConfig("llm:\n  url: https://llm.example.com/v1\n  remote_approved: https://llm.example.com/v1\n  ca_file: corp-ca.pem\n")
	if err := os.WriteFile(caFile, ca, 0o644); err != nil {
		t.Fatal(err)
	}
	args := h.mustRun(Options{})
	tls := LLMTLS{CA: ca}
	relay := Relay{Mode: "openai", Upstream: "https://llm.example.com:443", HostHeader: "llm.example.com", Prefix: "/v1", Model: "qwen3-coder:30b", CAHash: tls.CAHash()}
	dir := filepath.Join(h.home, ".local", "share", "moatly", "llm-ca", tls.CAHash())
	back := h.serviceRun(RelayBackContainer(relay.Hash()))
	if want := "type=bind,src=" + dir + ",dst=/run/moatly-ca,readonly"; !hasArgPair(back, "--mount", want) {
		t.Errorf("back = %q, want --mount %s", back, want)
	}
	if !hasArgPair(back, "-e", "LLM_CA_FILE=/run/moatly-ca/ca.pem") {
		t.Errorf("back = %q, want -e LLM_CA_FILE=/run/moatly-ca/ca.pem", back)
	}
	set := SetHash(nil, relay.Hash())
	for _, a := range append(append(args, h.serviceRun(ProxyContainer(set))...), h.serviceRun(RelayContainer(relay.Hash()))...) {
		// コンテナの名前（moatly-llm-<hash>）は hash が ca で始まることがあるので、名前に紛れない形（パスと変数名）で探す
		if strings.Contains(a, "/run/moatly-ca") || strings.Contains(a, "/llm-ca/") || strings.Contains(a, "corp-ca.pem") || strings.Contains(a, "LLM_CA_FILE") {
			t.Errorf("エージェント・proxy・前の中継に CA が渡った: %q", a)
		}
	}
	if strings.Contains(h.stderr.String(), "WARNING") {
		t.Errorf("確かめは保たれているのに警告が出た: %q", h.stderr.String())
	}
}

func TestRun_ca_fileのファイルが無ければ何も作らずに止まる(t *testing.T) {
	h := newTestHost(t)
	h.ollama = false
	h.writeConfig("llm:\n  url: https://llm.example.com/v1\n  remote_approved: https://llm.example.com/v1\n  ca_file: missing.pem\n")
	err := h.run(Options{})
	if err == nil || !strings.Contains(err.Error(), "llm.ca_file") {
		t.Fatalf("Run() error = %v, want llm.ca_file のエラー", err)
	}
	for _, c := range h.fake.calls {
		if len(c) > 0 && (c[0] == "run" || c[0] == "build" || c[0] == "network") {
			t.Errorf("止まる前に何かを作った: %q", c)
		}
	}
	if h.execArgs != nil {
		t.Error("エージェントを起動した")
	}
}

func TestInsecureWarning_2行目は経路に割り込める相手が受け取れると言う(t *testing.T) {
	got := InsecureWarning("https://llm.example.com/v1")
	want := "WARNING: not verifying the TLS certificate of https://llm.example.com/v1 (llm.insecure_skip_verify).\n" +
		"Whoever can get onto the path to that server (with a spoofed DNS answer, or a machine in the middle) receives what the agent sends and the API key."
	if got != want {
		t.Errorf("InsecureWarning() =\n%s\nwant\n%s", got, want)
	}
}

// mkOut は、ホームの下に出力用のフォルダを作って、そのパスを返す。
func (h *testHost) mkOut(name string) string {
	h.t.Helper()
	p := filepath.Join(h.home, "notes", name)
	if err := os.MkdirAll(p, 0o700); err != nil {
		h.t.Fatal(err)
	}
	return p
}

func TestRun_outならそのフォルダをoutに書き込める形でマウントする(t *testing.T) {
	h := newTestHost(t)
	out := h.mkOut("12345")
	args := h.mustRun(Options{Out: out})
	if !hasArgPair(args, "--mount", "type=bind,src="+out+",dst=/out") {
		t.Errorf("exec = %q, want /out の書けるマウント", args)
	}
	if !hasArgPair(args, "--mount", "type=bind,src="+h.work+",dst=/work,readonly") {
		t.Errorf("exec = %q, want /work は読み取り専用のまま", args)
	}
}

func TestRun_outの相対パスは作業フォルダから解決しリンクは実体のパスにする(t *testing.T) {
	h := newTestHost(t)
	out := h.mkOut("12345")
	link := filepath.Join(h.home, "cases", "notes-link")
	if err := os.Symlink(out, link); err != nil {
		t.Fatal(err)
	}
	// 作業フォルダは <home>/cases/case1
	args := h.mustRun(Options{Out: "../notes-link"})
	if !hasArgPair(args, "--mount", "type=bind,src="+out+",dst=/out") {
		t.Errorf("exec = %q, want 実体のパス %s を /out に", args, out)
	}
}

func TestRun_outのフォルダが無ければmkdirの案内付きで止まり作らない(t *testing.T) {
	h := newTestHost(t)
	out := filepath.Join(h.home, "notes", "missing")
	err := h.run(Options{Out: out})
	if err == nil || !strings.Contains(err.Error(), "mkdir") {
		t.Errorf("Run() error = %v, want mkdir の案内", err)
	}
	if _, serr := os.Stat(out); !errors.Is(serr, os.ErrNotExist) {
		t.Errorf("出力用のフォルダを作った (stat error = %v)", serr)
	}
	if h.execArgs != nil {
		t.Error("止まらずに exec した")
	}
}

func TestRun_outがフォルダでなければ止まる(t *testing.T) {
	h := newTestHost(t)
	f := filepath.Join(h.home, "notes.txt")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.run(Options{Out: f}); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Errorf("Run() error = %v, want フォルダでないエラー", err)
	}
	if h.execArgs != nil {
		t.Error("止まらずに exec した")
	}
}

func TestRun_outが作業フォルダと重なれば理由と直し方を示して止まる(t *testing.T) {
	h := newTestHost(t)
	inside := filepath.Join(h.work, "notes")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{h.work, inside, filepath.Dir(h.work)} {
		err := h.run(Options{Out: out})
		if !errors.Is(err, sandbox.ErrOutDirOverlapsWork) || !strings.Contains(err.Error(), "outside the current folder") {
			t.Errorf("out %s: Run() error = %v, want 作業フォルダの外を使う案内", out, err)
		}
		if h.execArgs != nil {
			t.Errorf("out %s: 止まらずに exec した", out)
		}
	}
}

func TestRun_outが広すぎるかmoatlyの置き場所と重なれば止まる(t *testing.T) {
	h := newTestHost(t)
	h.writeConfig("")
	// ホームは既定の置き場所（~/.config/moatly など）を含み、先にそちらで止まる。広すぎる場合は置き場所をホームの外に置いて確かめる
	outside := filepath.Dir(h.home)
	homeLink := filepath.Join(h.home, "cases", "home-link")
	if err := os.Symlink(h.home, homeLink); err != nil {
		t.Fatal(err)
	}
	cases := map[string]error{
		h.home:   sandbox.ErrOutDirTooBroad,
		homeLink: sandbox.ErrOutDirTooBroad,
		filepath.Join(h.home, ".config", "moatly"): sandbox.ErrOutDirHoldsMoatly,
	}
	for out, want := range cases {
		if want == sandbox.ErrOutDirTooBroad {
			h.env["XDG_CONFIG_HOME"] = filepath.Join(outside, "xdg-config")
			h.env["XDG_DATA_HOME"] = filepath.Join(outside, "xdg-data")
		} else {
			delete(h.env, "XDG_CONFIG_HOME")
			delete(h.env, "XDG_DATA_HOME")
		}
		err := h.run(Options{Out: out})
		if !errors.Is(err, want) {
			t.Errorf("out %s: Run() error = %v, want %v", out, err, want)
		}
		if h.execArgs != nil {
			t.Errorf("out %s: 止まらずに exec した", out)
		}
	}
}

func TestRun_outにgitがあれば読み取り専用で重ねる(t *testing.T) {
	h := newTestHost(t)
	out := h.mkOut("repo")
	if err := os.Mkdir(filepath.Join(out, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	args := h.mustRun(Options{Out: out})
	if !hasArgPair(args, "--mount", "type=bind,src="+filepath.Join(out, ".git")+",dst=/out/.git,readonly") {
		t.Errorf("exec = %q, want /out/.git の読み取り専用のマウント", args)
	}
}

func TestRun_outのgitがシンボリックリンクならout向けの案内で止まる(t *testing.T) {
	h := newTestHost(t)
	out := h.mkOut("repo")
	if err := os.Symlink(filepath.Join(h.home, "elsewhere"), filepath.Join(out, ".git")); err != nil {
		t.Fatal(err)
	}
	err := h.run(Options{Out: out})
	if !errors.Is(err, sandbox.ErrOutGitNotPlain) {
		t.Fatalf("Run() error = %v, want ErrOutGitNotPlain", err)
	}
	if !strings.Contains(err.Error(), "symbolic link") || !strings.Contains(err.Error(), "another --out folder") || strings.Contains(err.Error(), "without --rw") {
		t.Errorf("error = %q, want --out 向けの案内（--rw の案内ではなく）", err)
	}
	if h.execArgs != nil {
		t.Error("止まらずに exec した")
	}
}
