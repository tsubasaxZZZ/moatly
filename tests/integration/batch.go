// Package integration は moatly の結合テスト（`go test -tags integration ./tests/integration/`）。
// このファイルの束（Batch）は、いくつかの項目を 1 回の起動で確かめる仕組み。コンテナに触らないので、
// 単体テスト（go test ./...）でも確かめる。
package integration

import (
	"fmt"
	"strings"
)

// Item は束の 1 項目。OK が true なら終了コード 0 を、false なら 0 以外を期待する。
type Item struct {
	Name string
	OK   bool
	Cmd  string
}

// Result は 1 項目の結果。Detail は FAIL のときの手がかり（項目の出力の終わり、または起動の出力）。
type Result struct {
	Name   string
	Pass   bool
	Detail string
}

// Batch は束。Add で足し、Run で 1 回の起動に流す。
type Batch struct{ items []Item }

func (b *Batch) Add(name string, ok bool, cmd string) {
	b.items = append(b.items, Item{Name: name, OK: ok, Cmd: cmd})
}

// Run は束を 1 つのスクリプトにして launch に渡し（launch はそれを柵の中の sh で流す）、項目ごとの結果を足した順に返す。
// 各項目は別のサブシェルで流れ、終了コードを印（@@moatly-batch）付きで返す。印の無い項目（起動の失敗・途中で止まった）は、
// ng を期待する項目も FAIL にする（起動の失敗を「届かなかった」と取り違えない）。流したら束は空になる。
// 束に入れてよいのは、互いに状態を変えない項目だけ。書く・状態を変える項目は入れないか、束の最後に置く。
func (b *Batch) Run(launch func(script string) (string, error)) []Result {
	items := b.items
	b.items = nil
	var s strings.Builder
	for i, it := range items {
		fmt.Fprintf(&s, "#item %d\no=$( (\n%s\n) 2>&1 </dev/null ); r=$?\n", i, it.Cmd)
		fmt.Fprintf(&s, "printf '%s %d %%s %%s\\n' \"$r\" \"$(printf '%%s' \"$o\" | tail -c 200 | tr '\\n' ' ')\"\n", marker, i)
	}
	out, _ := launch(s.String())
	lines := strings.Split(out, "\n")
	rs := make([]Result, len(items))
	for i, it := range items {
		rs[i] = Result{Name: it.Name}
		prefix := fmt.Sprintf("%s %d ", marker, i)
		got, found := "", false
		for _, l := range lines {
			if rest, ok := strings.CutPrefix(l, prefix); ok {
				rc, tail, _ := strings.Cut(rest, " ")
				got, found = tail, true
				rs[i].Pass = (rc == "0") == it.OK
				break
			}
		}
		if !found {
			rs[i].Detail = "(no result) " + lastBytes(withoutMarkers(lines), 300)
			continue
		}
		if !rs[i].Pass {
			rs[i].Detail = got
		}
	}
	return rs
}

const marker = "@@moatly-batch"

func withoutMarkers(lines []string) string {
	var keep []string
	for _, l := range lines {
		if !strings.HasPrefix(l, marker+" ") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

func lastBytes(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
