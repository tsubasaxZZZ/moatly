package sandbox

// テストリスト（柵の中で起動するときの計画を立てる）
//   [x] 今いるフォルダを /work に読み取り専用でマウントする
//   [x] --rw のときは書き込みできる形でマウントする
//   [x] つなぐのは外への経路がないネットワークだけ
//   [x] 権限を落とす（cap-drop ALL・no-new-privileges・ルートは読み取り専用）
//   [x] ホームのフォルダや / で実行したら、常に止める（--force は無い）
//   [x] 会話の履歴は、フォルダの場所ごとに分けた置き場所にマウントする
//   [x] 作業フォルダが moatly の設定・データの置き場所（Protected）と同じ・中・親なら止める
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
