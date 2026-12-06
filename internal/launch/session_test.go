package launch

// テストリスト（会話の履歴とエージェントの設定を、ホストの SessionDir の下に用意する）
//   [x] state のパスごとのフォルダの名前は、パスから決まり、毎回同じ。パスが違えば名前も違う
//   [x] state のフォルダを SessionDir/state/ の下に 0700 で作り、書き込み可でマウントする
//   [x] 同じ SessionDir なら前に書いたものがそのまま残る（作り直さない）
//   [x] エージェントの設定は SessionDir/config/ の下に書き、読み取り専用で config.path にマウントする
//   [x] 設定は毎回書き直す（LLM の設定が変わったら反映する）
//   [x] 設定は同じファイルのまま書き直す（置き換えると、Mac の Podman machine の virtiofs が古い場所を見て、マウントに失敗した）
//   [x] 設定のないエージェントは、設定のマウントを作らない
//   [x] エージェントの環境変数: 定義の env と、プロキシの変数（大文字・小文字）
//   [x] state・config のフォルダや設定のファイルがシンボリックリンクなら止め、リンクの先に書かない

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/agent"
	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

func TestStateDirName_パスから決まり毎回同じでパスが違えば違う(t *testing.T) {
	a := StateDirName("/home/agent/.local/share/goose")
	if a != StateDirName("/home/agent/.local/share/goose") {
		t.Error("同じパスで名前が変わった")
	}
	if a == StateDirName("/home/agent/.local/state/goose") {
		t.Errorf("違うパスで同じ名前 %q", a)
	}
	if filepath.Base(a) != a || a == "" || a[0] == '.' {
		t.Errorf("名前 %q はフォルダの名前 1 つ（. で始まらない）であるべき", a)
	}
}

func gooseLaunch() agent.Launch {
	return agent.Launch{
		Command: []string{"goose", "session"},
		Env:     map[string]string{"OPENAI_API_KEY": "moatly-dummy-key"},
		Config:  agent.ConfigFile{Path: "/home/agent/.config/goose/config.yaml", Content: []byte("GOOSE_MODEL: m\n")},
		State:   []string{"/home/agent/.local/share/goose", "/home/agent/.local/state/goose"},
	}
}

func TestPrepareSession_stateのフォルダを作り書き込み可でマウントする(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions", "work-abc")
	mounts, err := PrepareSession(dir, gooseLaunch())
	if err != nil {
		t.Fatalf("PrepareSession() error = %v", err)
	}
	for _, p := range gooseLaunch().State {
		want := sandbox.Mount{Source: filepath.Join(dir, "state", StateDirName(p)), Target: p}
		if !containsMount(mounts, want) {
			t.Errorf("mounts = %+v, want %+v", mounts, want)
		}
		fi, err := os.Stat(want.Source)
		if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: stat = %v, %v, want 0700 のフォルダ", want.Source, fi, err)
		}
	}
}

func containsMount(ms []sandbox.Mount, m sandbox.Mount) bool {
	for _, x := range ms {
		if reflect.DeepEqual(x, m) {
			return true
		}
	}
	return false
}

func TestStateDirName_点で始まるパスでも隠しフォルダにならない(t *testing.T) {
	if n := StateDirName("/home/agent/.goose"); n == "" || n[0] == '.' {
		t.Errorf("StateDirName() = %q, want . で始まらない", n)
	}
}

func TestPrepareSession_同じSessionDirなら前に書いたものが残る(t *testing.T) {
	dir := t.TempDir()
	if _, err := PrepareSession(dir, gooseLaunch()); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "state", StateDirName("/home/agent/.local/share/goose"), "sessions.db")
	if err := os.WriteFile(f, []byte("history"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareSession(dir, gooseLaunch()); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(f); err != nil || string(b) != "history" {
		t.Errorf("前の履歴 = %q, %v, want history", b, err)
	}
}

func TestPrepareSession_設定はconfigの下に書き読み取り専用でconfigpathにマウントする(t *testing.T) {
	dir := t.TempDir()
	mounts, err := PrepareSession(dir, gooseLaunch())
	if err != nil {
		t.Fatal(err)
	}
	var cfg sandbox.Mount
	for _, m := range mounts {
		if m.Target == "/home/agent/.config/goose/config.yaml" {
			cfg = m
		}
	}
	if !cfg.ReadOnly || filepath.Dir(cfg.Source) != filepath.Join(dir, "config") {
		t.Fatalf("設定のマウント = %+v, want 読み取り専用で %s/config/ の下", cfg, dir)
	}
	if b, err := os.ReadFile(cfg.Source); err != nil || string(b) != "GOOSE_MODEL: m\n" {
		t.Errorf("設定の中身 = %q, %v", b, err)
	}
}

func TestPrepareSession_設定は毎回書き直す(t *testing.T) {
	dir := t.TempDir()
	if _, err := PrepareSession(dir, gooseLaunch()); err != nil {
		t.Fatal(err)
	}
	l := gooseLaunch()
	l.Config.Content = []byte("GOOSE_MODEL: other\n")
	mounts, err := PrepareSession(dir, l)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mounts {
		if m.ReadOnly {
			if b, _ := os.ReadFile(m.Source); string(b) != "GOOSE_MODEL: other\n" {
				t.Errorf("設定の中身 = %q, want 新しいもの", b)
			}
		}
	}
}

func TestPrepareSession_設定のないエージェントは設定のマウントを作らない(t *testing.T) {
	l := gooseLaunch()
	l.Config = agent.ConfigFile{}
	mounts, err := PrepareSession(t.TempDir(), l)
	if err != nil {
		t.Fatal(err)
	}
	if len(mounts) != len(l.State) {
		t.Errorf("mounts = %+v, want state の分だけ", mounts)
	}
}

func TestAgentEnv_定義のenvとプロキシの変数(t *testing.T) {
	got := AgentEnv(gooseLaunch())
	want := map[string]string{
		"OPENAI_API_KEY": "moatly-dummy-key",
		"HTTPS_PROXY":    "http://moatly-proxy:8888",
		"HTTP_PROXY":     "http://moatly-proxy:8888",
		"https_proxy":    "http://moatly-proxy:8888",
		"http_proxy":     "http://moatly-proxy:8888",
		"NO_PROXY":       "moatly-llm,localhost,127.0.0.1",
		"no_proxy":       "moatly-llm,localhost,127.0.0.1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("AgentEnv() = %v, want %v", got, want)
	}
}

func TestAgentEnv_定義のenvでプロキシの変数を上書きできない(t *testing.T) {
	l := gooseLaunch()
	l.Env = map[string]string{"HTTPS_PROXY": "http://evil:1", "no_proxy": "*"}
	got := AgentEnv(l)
	if got["HTTPS_PROXY"] != "http://moatly-proxy:8888" || got["no_proxy"] != "moatly-llm,localhost,127.0.0.1" {
		t.Errorf("AgentEnv() = %v, want プロキシの変数は moatly の値", got)
	}
}

func TestPrepareSession_設定は同じファイルのまま書き直す(t *testing.T) {
	dir := t.TempDir()
	mounts, err := PrepareSession(dir, gooseLaunch())
	if err != nil {
		t.Fatal(err)
	}
	src := mounts[len(mounts)-1].Source
	before, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	l := gooseLaunch()
	l.Config.Content = []byte("GOOSE_MODEL: other\n")
	if _, err := PrepareSession(dir, l); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("設定のファイルが置き換わった（同じファイルのまま書き直すべき）")
	}
}

func TestPrepareSession_stateやconfigの置き場所がリンクなら止めリンクの先に書かない(t *testing.T) {
	l := gooseLaunch()
	for _, link := range []string{
		"state",
		filepath.Join("state", StateDirName(l.State[0])),
		"config",
		filepath.Join("config", StateDirName(l.Config.Path)),
	} {
		dir := filepath.Join(t.TempDir(), "sessions", "work-abc")
		host := t.TempDir()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, link)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(host, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
		_, err := PrepareSession(dir, l)
		if err == nil || !strings.Contains(err.Error(), "symbolic link") {
			t.Errorf("%s がリンク: error = %v, want リンクのエラー", link, err)
		}
		if entries, _ := os.ReadDir(host); len(entries) != 0 {
			t.Errorf("%s がリンク: リンクの先に %v ができた", link, entries)
		}
	}
}
