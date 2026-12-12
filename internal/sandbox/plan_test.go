package sandbox

// テストリスト（柵の中で起動するときの計画を立てる）
//   [x] 今いるフォルダを /work に読み取り専用でマウントする
//   [x] --rw のときは書き込みできる形でマウントする
//   [x] つなぐのは外への経路がないネットワークだけ
//   [x] 権限を落とす（cap-drop ALL・no-new-privileges・ルートは読み取り専用）
//   [x] ホームのフォルダや / で実行したら、常に止める（--force は無い）
//   [x] 会話の履歴は、フォルダの場所ごとに分けた置き場所にマウントする
//   [x] 作業フォルダが moatly の設定・データの置き場所（Protected）と同じ・中・親なら止める
//   [x] --rw で作業フォルダの直下の .git がフォルダなら、/work/.git に読み取り専用で重ねる
//   [x] --rw で .git がファイル（git worktree の gitdir: を書いたもの）なら、そのファイルを読み取り専用で重ねる
//   [x] 重ねるマウントは /work のあと（先に重ねると /work に隠れる）
//   [x] --rw で .git が無ければ、今までどおり /work だけ
//   [x] --rw なしなら .git を重ねない（全体が読み取り専用）
//   [x] --rw で .git がシンボリックリンク（など、フォルダでもファイルでもないもの）なら止める
//   [x] --rw なしなら .git がシンボリックリンクでも止めない
//   [x] --out なら、そのフォルダを /out に書き込める形でマウントする（/work は読み取り専用のまま）
//   [x] --out なしなら /out は無い
//   [x] 出力フォルダが作業フォルダと同じ・中・親なら止める
//   [x] 出力フォルダがホームや / やホームの上なら止める
//   [x] 出力フォルダが moatly の置き場所と重なれば止める
//   [x] 出力フォルダの直下の .git がフォルダかファイルなら /out/.git に読み取り専用で重ねる（/out のあと）
//   [x] 出力フォルダの .git がシンボリックリンクなどなら止める
//   [ ] エージェントの定義（goose）から、起動のコマンドと設定を組み立てる
// 別の部品のテストリストへ移したもの
//   設定で workdir: rw なら --rw がなくても書ける → 設定を読む部品（Plan には RW として渡る）
//   秘密を agent の環境変数に入れない → ランタイムの引数に直す部品（Plan はホストの環境変数を受け取らない）

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// mustPlan は計画を立て、エラーならテストを止める。
func mustPlan(t *testing.T, in Input) Spec {
	t.Helper()
	spec, err := Plan(in)
	if err != nil {
		t.Fatalf("Plan() error = %v", err)
	}
	return spec
}

// alice は、ホームの下のふつうのフォルダで実行したときの入力。
func alice() Input {
	return Input{WorkDir: "/Users/alice/data/case1", Home: "/Users/alice", StateDir: "/Users/alice/.local/share/moatly"}
}

func TestPlan_今いるフォルダを読み取り専用でworkにマウントする(t *testing.T) {
	spec := mustPlan(t, Input{WorkDir: "/Users/alice/data/case1", Home: "/Users/alice"})
	m, ok := spec.MountAt("/work")
	if !ok {
		t.Fatalf("/work へのマウントがない: %+v", spec.Mounts)
	}
	if m.Source != "/Users/alice/data/case1" {
		t.Errorf("Source = %q, want 今いるフォルダ", m.Source)
	}
	if !m.ReadOnly {
		t.Errorf("ReadOnly = false, want 初期値は読み取り専用")
	}
}

func TestPlan_rwを指定するとworkに書き込める(t *testing.T) {
	spec := mustPlan(t, Input{WorkDir: "/Users/alice/src/app", Home: "/Users/alice", RW: true})
	m, _ := spec.MountAt("/work")
	if m.ReadOnly {
		t.Errorf("ReadOnly = true, want --rw なら書き込める")
	}
}

func TestPlan_つなぐのは外への経路がないネットワークだけ(t *testing.T) {
	spec := mustPlan(t, Input{WorkDir: "/Users/alice/data/case1", Home: "/Users/alice"})
	if len(spec.Networks) != 1 || spec.Networks[0] != NetworkInternal {
		t.Errorf("Networks = %v, want [%s] だけ", spec.Networks, NetworkInternal)
	}
}

func TestPlan_権限を落とす(t *testing.T) {
	spec := mustPlan(t, alice())
	if !spec.DropAllCapabilities {
		t.Error("DropAllCapabilities = false, want すべての capability を落とす")
	}
	if !spec.NoNewPrivileges {
		t.Error("NoNewPrivileges = false, want 権限を上げられない")
	}
	if !spec.ReadOnlyRoot {
		t.Error("ReadOnlyRoot = false, want イメージ側は書き換えられない")
	}
}

func TestPlan_広すぎるフォルダでは止める(t *testing.T) {
	cases := []struct {
		name    string
		workDir string
	}{
		{"ホームのフォルダ", "/Users/alice"},
		{"ルート", "/"},
		{"ホームの上のフォルダ", "/Users"},
		{"末尾にスラッシュがあってもホーム", "/Users/alice/"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Plan(Input{WorkDir: c.workDir, Home: "/Users/alice"})
			if !errors.Is(err, ErrWorkDirTooBroad) {
				t.Errorf("Plan(%q) error = %v, want ErrWorkDirTooBroad", c.workDir, err)
			}
		})
	}
}

func TestPlan_ホームの名前で始まる別のフォルダは止めない(t *testing.T) {
	mustPlan(t, Input{WorkDir: "/Users/alice2", Home: "/Users/alice"})
}

func TestPlan_履歴はStateDirの下にフォルダごとに置く(t *testing.T) {
	spec := mustPlan(t, alice())
	want := "/Users/alice/.local/share/moatly/sessions/"
	if !strings.HasPrefix(spec.SessionDir, want) {
		t.Errorf("SessionDir = %q, want %s の下", spec.SessionDir, want)
	}
	if !strings.HasPrefix(filepath.Base(spec.SessionDir), "case1-") {
		t.Errorf("SessionDir = %q, want フォルダ名（case1-）で始まる", spec.SessionDir)
	}
}

func TestPlan_同じフォルダなら同じ履歴の置き場所になる(t *testing.T) {
	a, b := mustPlan(t, alice()), mustPlan(t, alice())
	if a.SessionDir != b.SessionDir {
		t.Errorf("SessionDir が変わった: %q != %q", a.SessionDir, b.SessionDir)
	}
}

func TestPlan_名前が同じでも場所が違えば履歴は別になる(t *testing.T) {
	in2 := alice()
	in2.WorkDir = "/Users/alice/old/case1"
	a, b := mustPlan(t, alice()), mustPlan(t, in2)
	if a.SessionDir == b.SessionDir {
		t.Errorf("SessionDir が同じ: %q", a.SessionDir)
	}
}

func TestPlan_作業フォルダがmoatlyの置き場所と重なれば止める(t *testing.T) {
	// 置き場所が見えるとキーが読め、--rw なら設定を書き換えて次の起動で柵を広げられる
	protected := []string{"/Users/alice/.config/moatly", "/Users/alice/.local/share/moatly"}
	for dir, ok := range map[string]bool{
		"/Users/alice/.config/moatly":               false,
		"/Users/alice/.config/moatly/profiles":      false,
		"/Users/alice/.config":                      false,
		"/Users/alice/.local/share/moatly/sessions": false,
		"/Users/alice/.local":                       false,
		"/Users/alice":                              false,
		"/":                                         false,
		"/Users/alice/.config/moatlyx":              true,
		"/Users/alice/.config/goose":                true,
		"/Users/alice/data/case1":                   true,
	} {
		_, err := Plan(Input{WorkDir: dir, Home: "/Users/bob", Protected: protected})
		if (err == nil) != ok {
			t.Errorf("Plan(%s) error = %v, want ok=%v", dir, err, ok)
		}
		if err != nil && !errors.Is(err, ErrWorkDirHoldsMoatly) {
			t.Errorf("Plan(%s) error = %v, want ErrWorkDirHoldsMoatly", dir, err)
		}
	}
}

// rwWithGit は、--rw で、作業フォルダの直下の .git が kind のときの入力。
func rwWithGit(kind GitEntry) Input {
	in := alice()
	in.RW = true
	in.Git = kind
	return in
}

func TestPlan_rwでgitがフォルダなら読み取り専用で重ねる(t *testing.T) {
	spec := mustPlan(t, rwWithGit(GitDir))
	m, ok := spec.MountAt("/work/.git")
	if !ok {
		t.Fatalf("/work/.git へのマウントがない: %+v", spec.Mounts)
	}
	if m.Source != "/Users/alice/data/case1/.git" || !m.ReadOnly {
		t.Errorf("mount = %+v, want 作業フォルダの .git を読み取り専用で", m)
	}
	if w, _ := spec.MountAt("/work"); w.ReadOnly {
		t.Errorf("/work = %+v, want /work は書けるまま", w)
	}
}

func TestPlan_rwでgitが無ければworkだけ(t *testing.T) {
	spec := mustPlan(t, rwWithGit(GitNone))
	if len(spec.Mounts) != 1 {
		t.Errorf("Mounts = %+v, want /work だけ", spec.Mounts)
	}
}

func TestPlan_rwでgitがファイルならそのファイルを読み取り専用で重ねる(t *testing.T) {
	// ファイルを書き換えて、作業フォルダの中の偽の gitdir を指させる手を塞ぐ
	spec := mustPlan(t, rwWithGit(GitFile))
	m, ok := spec.MountAt("/work/.git")
	if !ok {
		t.Fatalf("/work/.git へのマウントがない: %+v", spec.Mounts)
	}
	if m.Source != "/Users/alice/data/case1/.git" || !m.ReadOnly {
		t.Errorf("mount = %+v, want 作業フォルダの .git を読み取り専用で", m)
	}
}

func TestPlan_rwなしならgitを重ねない(t *testing.T) {
	// 全体が読み取り専用なので要らない
	for _, kind := range []GitEntry{GitDir, GitFile, GitSymlink, GitOther} {
		in := rwWithGit(kind)
		in.RW = false
		spec := mustPlan(t, in)
		if len(spec.Mounts) != 1 || !spec.Mounts[0].ReadOnly {
			t.Errorf("kind %d: Mounts = %+v, want 読み取り専用の /work だけ", kind, spec.Mounts)
		}
	}
}

func TestPlan_重ねるマウントはworkのあと(t *testing.T) {
	// 先に重ねると、あとの /work のマウントに隠れて書けてしまう
	spec := mustPlan(t, rwWithGit(GitDir))
	if len(spec.Mounts) != 2 || spec.Mounts[0].Target != "/work" || spec.Mounts[1].Target != "/work/.git" {
		t.Errorf("Mounts = %+v, want /work, /work/.git の順", spec.Mounts)
	}
}

func TestPlan_rwでgitがシンボリックリンクなどなら止める(t *testing.T) {
	// 何を指すか分からない。重ねても、指す先を守れるとは限らない
	for _, kind := range []GitEntry{GitSymlink, GitOther} {
		_, err := Plan(rwWithGit(kind))
		if !errors.Is(err, ErrGitNotPlain) {
			t.Errorf("kind %d: error = %v, want ErrGitNotPlain", kind, err)
		}
	}
}

// withOut は、出力フォルダを指定したときの入力。
func withOut() Input {
	in := alice()
	in.OutDir = "/Users/alice/cases/12345-notes"
	return in
}

func TestPlan_outならそのフォルダをoutに書き込める形でマウントする(t *testing.T) {
	spec := mustPlan(t, withOut())
	m, ok := spec.MountAt("/out")
	if !ok {
		t.Fatalf("/out へのマウントがない: %+v", spec.Mounts)
	}
	if m.Source != "/Users/alice/cases/12345-notes" || m.ReadOnly {
		t.Errorf("mount = %+v, want 出力フォルダを書き込める形で", m)
	}
	if w, _ := spec.MountAt("/work"); !w.ReadOnly {
		t.Errorf("/work = %+v, want 作業フォルダは読み取り専用のまま", w)
	}
}

func TestPlan_outなしならoutは無い(t *testing.T) {
	if m, ok := mustPlan(t, alice()).MountAt("/out"); ok {
		t.Errorf("/out = %+v, want 無い", m)
	}
}

func TestPlan_出力フォルダが作業フォルダと重なれば止める(t *testing.T) {
	// 作業フォルダを含むなら --rw と同じになる。中なら害は小さいが、ルールを単純にしておく
	for dir, ok := range map[string]bool{
		"/Users/alice/data/case1":       false,
		"/Users/alice/data/case1/notes": false,
		"/Users/alice/data":             false,
		"/Users/alice/data/case1x":      true,
		"/Users/alice/data/case2":       true,
	} {
		in := alice()
		in.OutDir = dir
		_, err := Plan(in)
		if (err == nil) != ok {
			t.Errorf("OutDir %s: error = %v, want ok=%v", dir, err, ok)
		}
		if err != nil && !errors.Is(err, ErrOutDirOverlapsWork) {
			t.Errorf("OutDir %s: error = %v, want ErrOutDirOverlapsWork", dir, err)
		}
	}
}

func TestPlan_出力フォルダが広すぎれば止める(t *testing.T) {
	// 書けるだけでなく見えるので、~/.ssh などの秘密が柵の中に入ってしまう
	for _, dir := range []string{"/Users/alice", "/", "/Users", "/Users/alice/"} {
		in := Input{WorkDir: "/Volumes/data/case1", Home: "/Users/alice", OutDir: dir}
		_, err := Plan(in)
		if !errors.Is(err, ErrOutDirTooBroad) {
			t.Errorf("OutDir %q: error = %v, want ErrOutDirTooBroad", dir, err)
		}
	}
}

func TestPlan_出力フォルダがmoatlyの置き場所と重なれば止める(t *testing.T) {
	// キーが読め、設定を書き換えて次の起動で柵を広げられる
	protected := []string{"/Users/alice/.config/moatly", "/Users/alice/.local/share/moatly"}
	for dir, ok := range map[string]bool{
		"/Users/alice/.config/moatly":               false,
		"/Users/alice/.config/moatly/profiles":      false,
		"/Users/alice/.config":                      false,
		"/Users/alice/.local/share/moatly/sessions": false,
		"/Users/alice/.config/moatlyx":              true,
		"/Users/alice/notes":                        true,
	} {
		in := alice()
		in.Protected = protected
		in.OutDir = dir
		_, err := Plan(in)
		if (err == nil) != ok {
			t.Errorf("OutDir %s: error = %v, want ok=%v", dir, err, ok)
		}
		if err != nil && !errors.Is(err, ErrOutDirHoldsMoatly) {
			t.Errorf("OutDir %s: error = %v, want ErrOutDirHoldsMoatly", dir, err)
		}
	}
}

func TestPlan_出力フォルダのgitがフォルダかファイルならoutのあとに読み取り専用で重ねる(t *testing.T) {
	// 出力フォルダが git のリポジトリでも、フックや設定を書き換えられないようにする（--rw の .git と同じ）
	for _, kind := range []GitEntry{GitDir, GitFile} {
		in := withOut()
		in.OutGit = kind
		spec := mustPlan(t, in)
		n := len(spec.Mounts)
		if n < 2 || spec.Mounts[n-2].Target != "/out" || spec.Mounts[n-1].Target != "/out/.git" {
			t.Fatalf("kind %d: Mounts = %+v, want 最後が /out, /out/.git の順", kind, spec.Mounts)
		}
		if m := spec.Mounts[n-1]; m.Source != "/Users/alice/cases/12345-notes/.git" || !m.ReadOnly {
			t.Errorf("kind %d: mount = %+v, want 出力フォルダの .git を読み取り専用で", kind, m)
		}
	}
}

func TestPlan_出力フォルダにgitが無ければoutだけ(t *testing.T) {
	if m, ok := mustPlan(t, withOut()).MountAt("/out/.git"); ok {
		t.Errorf("/out/.git = %+v, want 無い", m)
	}
}

func TestPlan_出力フォルダのgitがシンボリックリンクなどなら止める(t *testing.T) {
	for _, kind := range []GitEntry{GitSymlink, GitOther} {
		in := withOut()
		in.OutGit = kind
		if _, err := Plan(in); !errors.Is(err, ErrOutGitNotPlain) {
			t.Errorf("kind %d: error = %v, want ErrOutGitNotPlain", kind, err)
		}
	}
}

func TestPlan_出力フォルダのgitのエラーはErrGitNotPlainでもある(t *testing.T) {
	in := withOut()
	in.OutGit = GitSymlink
	if _, err := Plan(in); !errors.Is(err, ErrGitNotPlain) {
		t.Errorf("error = %v, want ErrGitNotPlain としても見分けられる", err)
	}
}
