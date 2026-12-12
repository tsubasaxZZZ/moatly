// Package sandbox は、エージェントを柵の中で起動するときの計画（何をどうマウントし、どこにつなぐか）を立てる。
// コンテナランタイムには依存しない。計画をランタイムの引数に直すのは別の部品の仕事。
package sandbox

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// NetworkInternal はエージェントをつなぐネットワークの名前の頭。外への経路がない（出口のコンテナだけが外に出られる）。
// 実際には launch が、宛先の組み合わせごとの moatly-internal-<hash> に置き換える。
const NetworkInternal = "moatly-internal"

// ErrWorkDirTooBroad は、ホームのフォルダや / のように広すぎるフォルダで実行しようとしたときのエラー。
// 丸ごと見せると ~/.ssh などの秘密まで柵の中に入ってしまう。
var ErrWorkDirTooBroad = errors.New("work dir is too broad")

// ErrWorkDirHoldsMoatly は、作業フォルダが moatly の設定・データの置き場所と重なるときのエラー。
var ErrWorkDirHoldsMoatly = errors.New("work dir overlaps an moatly folder")

// ErrGitNotPlain は、--rw のとき、作業フォルダの直下の .git がフォルダでもファイルでもない（シンボリックリンクなど）ときのエラー。
// 何を指すか分からず、読み取り専用で重ねても守れるとは限らない。
var ErrGitNotPlain = errors.New(".git is neither a folder nor a file")

// ErrOutDirOverlapsWork は、出力用のフォルダが作業フォルダと同じか、中か、親のときのエラー。
// 作業フォルダを含むと、読み取り専用にしたはずのデータまで書けてしまう。
var ErrOutDirOverlapsWork = errors.New("out dir overlaps the work dir")

// ErrOutDirTooBroad は、出力用のフォルダがホームのフォルダや / のように広すぎるときのエラー。
var ErrOutDirTooBroad = errors.New("out dir is too broad")

// ErrOutDirHoldsMoatly は、出力用のフォルダが moatly の設定・データの置き場所と重なるときのエラー。
var ErrOutDirHoldsMoatly = errors.New("out dir overlaps an moatly folder")

// ErrOutGitNotPlain は、出力用のフォルダの直下の .git がフォルダでもファイルでもないときのエラー（ErrGitNotPlain でもある）。
// 作業フォルダの .git と分けるのは、直し方の案内が違うため。
var ErrOutGitNotPlain = fmt.Errorf("out dir: %w", ErrGitNotPlain)

// Input は計画を立てるための入力。
type Input struct {
	WorkDir string // moatly を実行したフォルダ
	Home    string // 利用者のホームのフォルダ
	RW      bool   // 今いるフォルダに書き込めるようにする
	// StateDir は moatly の置き場所（~/.local/share/moatly）。会話の履歴などを置く
	StateDir string
	// Protected は、作業フォルダと重なってはいけないフォルダ（moatly の設定・データの置き場所。実体のパス）
	Protected []string
	// Git は、作業フォルダの直下の .git が何か（呼ぶ側が os.Lstat で調べる。計画はファイルシステムに触らない）
	Git GitEntry
	// OutDir は、エージェントが書ける出力用のフォルダ（--out。実体のパス）。空なら無し
	OutDir string
	// OutGit は、出力用のフォルダの直下の .git が何か（Git と同じく呼ぶ側が調べる）
	OutGit GitEntry
}

// GitEntry は、作業フォルダの直下の .git の種類。
type GitEntry int

const (
	GitNone    GitEntry = iota // 無い
	GitDir                     // フォルダ（ふつうのリポジトリ）
	GitFile                    // ファイル（git worktree などの gitdir: を書いたもの）
	GitSymlink                 // シンボリックリンク
	GitOther                   // フォルダでもファイルでもシンボリックリンクでもないもの
)

// Mount はホストのフォルダをコンテナの中に見せる指定。
type Mount struct {
	Source   string
	Target   string
	ReadOnly bool
}

// Spec は柵の中で起動するときの計画。
type Spec struct {
	Mounts   []Mount
	Networks []string
	// SessionDir は、このフォルダ用の会話の履歴の置き場所（ホスト側）
	SessionDir string

	DropAllCapabilities bool // すべての capability を落とす
	NoNewPrivileges     bool // setuid などで権限を上げられない
	ReadOnlyRoot        bool // イメージ側（ルートのファイルシステム）は書き換えられない
}

// MountAt はコンテナの中の path へのマウントを探す。
func (s Spec) MountAt(target string) (Mount, bool) {
	for _, m := range s.Mounts {
		if m.Target == target {
			return m, true
		}
	}
	return Mount{}, false
}

// Plan は計画を立てる。
func Plan(in Input) (Spec, error) {
	for _, p := range in.Protected {
		if overlaps(filepath.Clean(in.WorkDir), filepath.Clean(p)) {
			// 見せない: キーが読め、--rw なら設定を書き換えて次の起動で柵を広げられる
			return Spec{}, fmt.Errorf("%w: %s holds or is inside %s", ErrWorkDirHoldsMoatly, in.WorkDir, p)
		}
	}
	if tooBroad(in.WorkDir, in.Home) {
		return Spec{}, fmt.Errorf("%w: %s", ErrWorkDirTooBroad, in.WorkDir)
	}
	mounts := []Mount{{Source: in.WorkDir, Target: "/work", ReadOnly: !in.RW}}
	if in.RW {
		// .git のフックや設定は git diff に出ず、あとで人が手元で git を打つだけで柵の外で動く。
		// /work は書けるまま、.git だけを読み取り専用で重ねる（/work のあとに置かないと隠れる）
		m, err := gitMount(in.WorkDir, "/work", in.Git, ErrGitNotPlain)
		if err != nil {
			return Spec{}, err
		}
		mounts = append(mounts, m...)
	}
	if in.OutDir != "" {
		out, err := outMounts(in)
		if err != nil {
			return Spec{}, err
		}
		mounts = append(mounts, out...)
	}
	return Spec{
		Mounts:              mounts,
		Networks:            []string{NetworkInternal},
		SessionDir:          sessionDir(in.StateDir, in.WorkDir),
		DropAllCapabilities: true,
		NoNewPrivileges:     true,
		ReadOnlyRoot:        true,
	}, nil
}

// outMounts は、出力用のフォルダ（--out）を /out に書き込める形で見せるマウントを返す。
// 見せてよいフォルダかは作業フォルダと同じ基準で決め、作業フォルダとは重ねない（重なると作業フォルダまで書ける）。
func outMounts(in Input) ([]Mount, error) {
	out := filepath.Clean(in.OutDir)
	for _, p := range in.Protected {
		if overlaps(out, filepath.Clean(p)) {
			return nil, fmt.Errorf("%w: %s holds or is inside %s", ErrOutDirHoldsMoatly, in.OutDir, p)
		}
	}
	if tooBroad(out, in.Home) {
		return nil, fmt.Errorf("%w: %s", ErrOutDirTooBroad, in.OutDir)
	}
	if overlaps(out, filepath.Clean(in.WorkDir)) {
		return nil, fmt.Errorf("%w: %s and %s", ErrOutDirOverlapsWork, in.OutDir, in.WorkDir)
	}
	// 出力用のフォルダも書けるので、直下の .git は --rw の /work と同じく読み取り専用で重ねる
	g, err := gitMount(in.OutDir, "/out", in.OutGit, ErrOutGitNotPlain)
	if err != nil {
		return nil, err
	}
	return append([]Mount{{Source: in.OutDir, Target: "/out"}}, g...), nil
}

// gitMount は、書けるフォルダ dir（コンテナの中では target）の直下の .git を読み取り専用で重ねるマウントを返す。
// .git がフォルダでもファイルでもなければ、何を指すか分からないので notPlain で止める。
func gitMount(dir, target string, kind GitEntry, notPlain error) ([]Mount, error) {
	switch kind {
	case GitDir, GitFile:
		return []Mount{{Source: filepath.Join(dir, ".git"), Target: target + "/.git", ReadOnly: true}}, nil
	case GitSymlink, GitOther:
		return nil, fmt.Errorf("%w: %s", notPlain, filepath.Join(dir, ".git"))
	}
	return nil, nil
}

// tooBroad は、dir がホームのフォルダそのもの、またはホームを含む上のフォルダ（/ も含む）か。
func tooBroad(dir, home string) bool {
	dir, home = filepath.Clean(dir), filepath.Clean(home)
	if dir == home || dir == "/" {
		return true
	}
	return strings.HasPrefix(home, dir+"/")
}

// overlaps は、a と b が同じか、一方がもう一方の下にあるか。
func overlaps(a, b string) bool {
	return a == b || strings.HasPrefix(b, strings.TrimSuffix(a, "/")+"/") || strings.HasPrefix(a, b+"/")
}

// sessionDir は、フォルダの場所ごとの会話の履歴の置き場所。
// 人が見て分かるようにフォルダ名を先頭に付け、同じ名前の別のフォルダと混ざらないよう場所から作った識別子を足す。
func sessionDir(stateDir, workDir string) string {
	workDir = filepath.Clean(workDir)
	sum := sha256.Sum256([]byte(workDir))
	return filepath.Join(stateDir, "sessions", filepath.Base(workDir)+"-"+hex.EncodeToString(sum[:])[:12])
}
