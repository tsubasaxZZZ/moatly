package launch

// テストリスト（プロファイルの state: ツールが書く場所を作業フォルダごとの置き場所からマウントする）
//   [x] state のパスを /home/agent/<path> に、<session>/profile-state/<path> から書き込み可でマウントする（フォルダは 0700）
//   [x] エージェントの設定のフォルダ（config.path のフォルダ）と同じ・親・子のパスは、パスとエージェントを言って止める
//   [x] エージェントの定義の state と同じ・親・子のパスも止める
//   [x] Run: state を書いたプロファイルを有効にしたときだけマウントする。書かなければ ~/.omc はマウントしない
//   [x] Run: 同じ作業フォルダなら、次の起動でも同じ置き場所をマウントする
//   [x] マウントの元のパス（sessionDir から下）の要素にシンボリックリンクがあれば止め、リンクの先にフォルダを作らない（エージェントが親の state にリンクを作り、次の起動で別の場所をマウントさせる手順の再現）
//   [x] 要素がフォルダでないファイルなら止める

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

func TestProfileStateMounts_stateをprofile_stateの下から書き込み可でマウントする(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions", "work-abc")
	mounts, err := ProfileStateMounts(dir, []string{".omc", ".cache/x"}, gooseLaunch(), "goose")
	if err != nil {
		t.Fatalf("ProfileStateMounts() error = %v", err)
	}
	for _, p := range []string{".omc", ".cache/x"} {
		want := sandbox.Mount{Source: filepath.Join(dir, "profile-state", p), Target: "/home/agent/" + p}
		if !containsMount(mounts, want) {
			t.Errorf("mounts = %+v, want %+v", mounts, want)
		}
		if fi, err := os.Stat(want.Source); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: stat = %v, %v, want 0700 のフォルダ", want.Source, fi, err)
		}
	}
}

func TestProfileStateMounts_エージェントの設定のフォルダと同じか親か子のパスはパスとエージェントを言って止める(t *testing.T) {
	// goose の設定は /home/agent/.config/goose/config.yaml（フォルダは root 所有で、設定を足させない）
	for st, ok := range map[string]bool{".config/goose": false, ".config": false, ".config/goose/extra": false, ".config/other": true, ".configx": true} {
		_, err := ProfileStateMounts(t.TempDir(), []string{st}, gooseLaunch(), "goose")
		if (err == nil) != ok {
			t.Errorf("state %q: error = %v", st, err)
		}
		if err != nil && (!strings.Contains(err.Error(), st) || !strings.Contains(err.Error(), "goose")) {
			t.Errorf("state %q: error = %v, want パスとエージェントの名前", st, err)
		}
	}
}

func TestProfileStateMounts_エージェントの定義のstateと同じか親か子のパスも止める(t *testing.T) {
	// goose の state は /home/agent/.local/share/goose と /home/agent/.local/state/goose
	for st, ok := range map[string]bool{".local/share/goose": false, ".local": false, ".local/state/goose/x": false, ".local/share/omc": true} {
		_, err := ProfileStateMounts(t.TempDir(), []string{st}, gooseLaunch(), "goose")
		if (err == nil) != ok || (err != nil && !strings.Contains(err.Error(), "goose")) {
			t.Errorf("state %q: error = %v", st, err)
		}
	}
}

// mountTo は、exec の引数のうち dst が target の --mount の値。なければ空。
func mountTo(args []string, target string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--mount" && strings.HasSuffix(withoutRelabel(args[i+1]), ",dst="+target) {
			return withoutRelabel(args[i+1])
		}
	}
	return ""
}

func TestRun_stateを書かないプロファイルではomcの置き場所をマウントしない(t *testing.T) {
	h := newTestHost(t)
	h.writeProfile("docs", "egress: [docs.redhat.com:443]\n")
	if m := mountTo(h.mustRun(Options{Profiles: []string{"docs"}}), "/home/agent/.omc"); m != "" {
		t.Errorf("~/.omc をマウントした: %s", m)
	}
}

func TestRun_stateを書いたプロファイルならその場所を書き込み可でマウントし次の起動でも同じ置き場所(t *testing.T) {
	h := newTestHost(t)
	h.writeProfile("rh", "state: [.omc]\n")
	first := mountTo(h.mustRun(Options{Profiles: []string{"rh"}}), "/home/agent/.omc")
	if first == "" || strings.HasSuffix(first, ",readonly") || !strings.Contains(first, "/profile-state/.omc,") {
		t.Fatalf("~/.omc のマウント = %q, want profile-state の下からの書き込み可のマウント", first)
	}
	if again := mountTo(h.mustRun(Options{Profiles: []string{"rh"}}), "/home/agent/.omc"); again != first {
		t.Errorf("2 回目 = %q, want %q", again, first)
	}
}

func TestRun_stateがエージェントの設定のフォルダとぶつかれば止める(t *testing.T) {
	h := newTestHost(t)
	h.writeProfile("bad", "state: [.config/goose]\n")
	if err := h.run(Options{Profiles: []string{"bad"}}); err == nil || !strings.Contains(err.Error(), ".config/goose") {
		t.Errorf("Run() error = %v, want ぶつかったパスを言うエラー", err)
	}
}

func TestProfileStateMounts_元のパスにリンクがあれば止めリンクの先にフォルダを作らない(t *testing.T) {
	// レビューの手順: 前の起動で .omc に書けたエージェントが profile-state/.omc/x をホストのフォルダへのリンクにし、
	// 次の起動で state .omc/x を持つプロファイルを有効にすると、リンクの先が書き込み可でマウントされていた
	dir := filepath.Join(t.TempDir(), "sessions", "work-abc")
	host := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "profile-state", ".omc"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(host, filepath.Join(dir, "profile-state", ".omc", "x")); err != nil {
		t.Fatal(err)
	}
	for _, st := range []string{".omc/x", ".omc/x/y"} {
		mounts, err := ProfileStateMounts(dir, []string{st}, gooseLaunch(), "goose")
		if err == nil || !strings.Contains(err.Error(), "symbolic link") {
			t.Errorf("state %q: mounts = %+v, error = %v, want リンクのエラー", st, mounts, err)
		}
	}
	if entries, _ := os.ReadDir(host); len(entries) != 0 {
		t.Errorf("リンクの先に %v ができた", entries)
	}
}

func TestProfileStateMounts_元のパスの要素がファイルなら止める(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions", "work-abc")
	if err := os.MkdirAll(filepath.Join(dir, "profile-state"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "profile-state", ".omc"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ProfileStateMounts(dir, []string{".omc"}, gooseLaunch(), "goose"); err == nil {
		t.Error("error = nil, want フォルダでないエラー")
	}
}
