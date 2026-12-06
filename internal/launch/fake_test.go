package launch

import (
	"errors"
	"strings"
)

// fakeEngine は、ランタイムの命令を実行せずに記録する偽物。
// 答えは、引数を空白でつないだ文字列の先頭で引く（長いものから）。
type fakeEngine struct {
	calls   [][]string
	replies map[string]string   // 先頭 → 標準出力
	fails   map[string]bool     // 先頭 → 失敗させる
	failN   map[string]int      // 先頭 → 失敗させる残りの回数（そのあとは replies で答える）
	queue   map[string][]string // 引数をつないだ文字列そのもの → 順に返す答え（使い切ったら replies で答える）
}

func newFake() *fakeEngine {
	return &fakeEngine{replies: map[string]string{}, fails: map[string]bool{}, failN: map[string]int{}, queue: map[string][]string{}}
}

func (f *fakeEngine) match(args []string) (string, bool) {
	line := strings.Join(args, " ")
	for k, n := range f.failN {
		if n > 0 && strings.HasPrefix(line, k) {
			f.failN[k] = n - 1
			return "", false
		}
	}
	for k, q := range f.queue {
		if len(q) > 0 && line == k {
			f.queue[k] = q[1:]
			return q[0], true
		}
	}
	best := ""
	for k := range f.replies {
		if strings.HasPrefix(line, k) && len(k) > len(best) {
			best = k
		}
	}
	for k := range f.fails {
		if strings.HasPrefix(line, k) && len(k) >= len(best) {
			return "", false
		}
	}
	return f.replies[best], true
}

func (f *fakeEngine) Output(args ...string) (string, error) {
	f.calls = append(f.calls, args)
	out, ok := f.match(args)
	if !ok {
		return "", errors.New("fake failure")
	}
	return out, nil
}

func (f *fakeEngine) Run(args ...string) error {
	_, err := f.Output(args...)
	return err
}

// called は、先頭が prefix の呼び出しがあったか。
func (f *fakeEngine) called(prefix string) bool {
	for _, c := range f.calls {
		if strings.HasPrefix(strings.Join(c, " "), prefix) {
			return true
		}
	}
	return false
}

// calledAfter は、先頭が after の呼び出しのあとに、先頭が prefix の呼び出しがあったか。
func (f *fakeEngine) calledAfter(after, prefix string) bool {
	seen := false
	for _, c := range f.calls {
		line := strings.Join(c, " ")
		if strings.HasPrefix(line, after) {
			seen = true
		} else if seen && strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}
