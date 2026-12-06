package integration

// 束（いくつかの項目を 1 回の起動で確かめる）のテスト。コンテナには触らない。起動の代わりに sh -c を使う。
//
// テストリスト
// - [x] 項目ごとに、名前と期待（ok/ng）どおりなら PASS を、足した順に返す
// - [x] 期待と違う項目は FAIL。合う項目は PASS のまま
// - [x] FAIL には、その項目の出力の終わりを付ける
// - [x] 起動が失敗して結果の印が無ければ、束の項目は（ng を期待する項目も）全部 FAIL。起動の出力を付ける
// - [x] 途中で起動が止まれば、印の無い残りの項目は FAIL
// - [x] 項目はそれぞれ別のサブシェルで流れる（exit・cd・変数が次の項目に響かない）
// - [x] 引用符（' と "）や $( ) を含むコマンドもそのまま流れる
// - [x] 流したら束は空になる（次の束に前の項目が残らない）
// - [x] 起動に渡すのは束のスクリプトだけ（引数は呼び出し側が付ける）

import (
	"os/exec"
	"strings"
	"testing"
)

func shLaunch(script string) (string, error) {
	out, err := exec.Command("sh", "-c", script).CombinedOutput()
	return string(out), err
}

func names(rs []Result, pass bool) []string {
	var n []string
	for _, r := range rs {
		if r.Pass == pass {
			n = append(n, r.Name)
		}
	}
	return n
}

func TestBatch_期待どおりならPASSを足した順に返す(t *testing.T) {
	var b Batch
	b.Add("a は ok", true, "true")
	b.Add("b は ng", false, "false")
	b.Add("c は ok", true, "echo hi; test 1 = 1")
	rs := b.Run(shLaunch)
	if got := strings.Join(names(rs, true), ","); got != "a は ok,b は ng,c は ok" {
		t.Fatalf("PASS = %q, results %+v", got, rs)
	}
}

func TestBatch_期待と違えばFAILで出力の終わりを付ける(t *testing.T) {
	var b Batch
	b.Add("d は ok のはず", true, `echo "the-output-of-d"; false`)
	b.Add("e は ng のはず", false, "true")
	b.Add("f は ok", true, "true")
	rs := b.Run(shLaunch)
	if got := strings.Join(names(rs, false), ","); got != "d は ok のはず,e は ng のはず" {
		t.Fatalf("FAIL = %q, results %+v", got, rs)
	}
	if !strings.Contains(rs[0].Detail, "the-output-of-d") {
		t.Errorf("FAIL の詳しい情報に項目の出力が無い: %q", rs[0].Detail)
	}
}

func TestBatch_起動が失敗すればngを期待する項目もFAIL(t *testing.T) {
	var b Batch
	b.Add("f は ng", false, "false")
	b.Add("g は ok", true, "true")
	rs := b.Run(func(string) (string, error) { return "launch failed: boom", exec.Command("false").Run() })
	if len(names(rs, true)) != 0 || len(rs) != 2 {
		t.Fatalf("全部 FAIL のはず: %+v", rs)
	}
	if !strings.Contains(rs[0].Detail, "boom") {
		t.Errorf("起動の出力が付かない: %q", rs[0].Detail)
	}
}

func TestBatch_途中で止まれば印の無い残りはFAIL(t *testing.T) {
	var b Batch
	b.Add("h は ok", true, "true")
	b.Add("i は ng", false, "false")
	b.Add("j は ng", false, "false")
	half := func(s string) (string, error) { // 2 つめの項目の前で止まる
		return shLaunch(s[:strings.Index(s, "#item 1\n")] + "exit 1\n")
	}
	rs := b.Run(half)
	if got := strings.Join(names(rs, true), ","); got != "h は ok" {
		t.Fatalf("PASS = %q, results %+v", got, rs)
	}
}

func TestBatch_項目は別のサブシェルで流れる(t *testing.T) {
	var b Batch
	b.Add("exit しても", false, "exit 3")
	b.Add("次の項目は流れる", true, "true")
	b.Add("cd と変数を変える", true, "cd / && X=leak")
	b.Add("前の cd と変数は残らない", true, `test "$(pwd)" != / && test -z "${X:-}"`)
	rs := b.Run(func(s string) (string, error) {
		c := exec.Command("sh", "-c", s)
		c.Dir = t.TempDir()
		out, err := c.CombinedOutput()
		return string(out), err
	})
	if len(names(rs, true)) != 4 {
		t.Fatalf("results %+v", rs)
	}
}

func TestBatch_引用符やコマンド置換を含むコマンドが流れる(t *testing.T) {
	var b Batch
	b.Add("引用符と $( )", true, `test "$(echo 'a b')" = 'a b' && echo "it's" | grep -q "'"`)
	rs := b.Run(shLaunch)
	if len(names(rs, true)) != 1 {
		t.Fatalf("results %+v", rs)
	}
}

func TestBatch_流したら束は空になる(t *testing.T) {
	var b Batch
	b.Add("k", true, "true")
	b.Run(shLaunch)
	b.Add("l", true, "true")
	rs := b.Run(shLaunch)
	if len(rs) != 1 || rs[0].Name != "l" || !rs[0].Pass {
		t.Fatalf("results %+v", rs)
	}
}

func TestBatch_起動には束のスクリプトだけを渡す(t *testing.T) {
	var b Batch
	b.Add("m", true, "true")
	var got string
	b.Run(func(s string) (string, error) { got = s; return shLaunch(s) })
	if !strings.HasPrefix(got, "#item 0\n") {
		t.Fatalf("script = %q", got)
	}
}
