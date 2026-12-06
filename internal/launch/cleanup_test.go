package launch

// テストリスト（Run: エージェントが終わったときの片付け）
//   [x] エージェントが終わったら、ほかに使う人のいない自分の組み合わせの proxy・ネットワークを消す
//   [x] エージェントの終了コードを返す（0 でなければ ExitError）
//   [x] 片付けに失敗しても終了コードを変えず、警告を 1 行出す
//   [x] エージェントが動いているあいだはリースを持ち、終わったら手放す
//   [x] 作るときのロックは、エージェントを動かす前に外す（片付けが自分のロックで止まらないことで、ほかのテストが確かめている）
//   [x] 起動のたびに、使ったエージェントのイメージ（moatly-agent:<hash>）を images.json に記録する
//   [x] エージェントが終わったら、14 日使っていないエージェントのイメージと名前の無い層も片付ける
//   [x] イメージの片付けに失敗しても終了コードを変えず、警告を 1 行出す（最初から通った: 今の警告の 1 行が、まとめたエラーの改行を ; に直すため）

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRun_エージェントが終わったら使う人のいない自分の組み合わせを片付ける(t *testing.T) {
	h := newTestHost(t)
	set := testSet()
	h.fake.replies["ps -a --format {{.Names}}"] = ProxyContainer(set) + "\n"
	h.fake.replies["container inspect --format "+inventoryFormat+" "+ProxyContainer(set)] = "|" + NetworkEgress + " " + InternalNetwork(set)
	h.fake.replies["network ls --format {{.Name}}"] = InternalNetwork(set) + "\n"
	h.mustRun(Options{})
	if !h.fake.called("rm -f "+ProxyContainer(set)) || !h.fake.called("network rm "+InternalNetwork(set)) {
		t.Errorf("calls = %q, want 自分の組み合わせの proxy とネットワークを消す", h.fake.calls)
	}
}

func TestRun_エージェントの終了コードを返す(t *testing.T) {
	h := newTestHost(t)
	h.exitCode = 3
	err := h.run(Options{})
	var ee ExitError
	if !errors.As(err, &ee) || ee.Code != 3 {
		t.Errorf("Run() error = %v, want ExitError{3}", err)
	}
}

func TestRun_片付けに失敗しても終了コードを変えず警告を1行出す(t *testing.T) {
	h := newTestHost(t)
	set := testSet()
	h.fake.replies["ps -a --format {{.Names}}"] = ProxyContainer(set) + "\n"
	h.fake.replies["container inspect --format "+inventoryFormat+" "+ProxyContainer(set)] = "|" + InternalNetwork(set)
	h.fake.fails["rm -f "+ProxyContainer(set)] = true
	h.exitCode = 0
	if err := h.run(Options{}); err != nil {
		t.Errorf("Run() error = %v, want nil（終了コードは 0 のまま）", err)
	}
	lines := strings.Split(strings.TrimSpace(h.stderr.String()), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "warning: could not clean up") || !strings.Contains(last, "moatly down") {
		t.Errorf("stderr = %q, want 警告を 1 行（moatly down の案内付き）", h.stderr.String())
	}
}

func TestRun_エージェントが動いているあいだはリースを持ち終わったら手放す(t *testing.T) {
	h := newTestHost(t)
	state := filepath.Join(h.home, ".local", "share", "moatly")
	set := testSet()
	var during []string
	h.onExec = func() { during = LiveLeases(state) }
	h.mustRun(Options{})
	if !slices.Equal(during, []string{set}) {
		t.Errorf("動いているあいだのリース = %q, want [%s]", during, set)
	}
	if after := LiveLeases(state); len(after) != 0 {
		t.Errorf("終わったあとのリース = %q, want 空", after)
	}
}

func TestRun_ほかのmoatlyがリースを持つ組み合わせは片付けない(t *testing.T) {
	h := newTestHost(t)
	state := filepath.Join(h.home, ".local", "share", "moatly")
	set := testSet()
	other, err := TakeLease(state, set)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	h.fake.replies["ps -a --format {{.Names}}"] = ProxyContainer(set) + "\n"
	h.fake.replies["container inspect --format "+inventoryFormat+" "+ProxyContainer(set)] = "|" + InternalNetwork(set)
	h.onExec = func() { h.fake.calls = nil } // エージェントが終わったあとの片付けだけを見る
	h.mustRun(Options{})
	if !h.fake.called("ps -a") || h.fake.called("rm -f "+ProxyContainer(set)) {
		t.Errorf("calls = %q, want 片付けで、ほかの moatly が使う proxy は消さない", h.fake.calls)
	}
}

func TestRun_使ったエージェントのイメージをimages_jsonに記録する(t *testing.T) {
	h := newTestHost(t)
	h.writeProfile("tools", "packages: [nmap]\n")
	base, _ := DefinitionHash(h.host().Defs, "agent")
	img := AgentImage + ":" + ProfileLayers{Packages: []string{"nmap"}}.Hash(base)
	h.fake.replies["image ls --filter label=moatly.hash"] = "111111111111 " + img + "\n" // 片付けのときにイメージはある
	h.mustRun(Options{Profiles: []string{"tools"}})
	state := filepath.Join(h.home, ".local", "share", "moatly")
	if got := LoadImageUsage(state)[img]; !got.Equal(day0) {
		t.Errorf("%s の記録 = %v, want %v", img, got, day0)
	}
}

func TestRun_エージェントが終わったら古いイメージと名前の無い層も片付ける(t *testing.T) {
	h := newTestHost(t)
	state := filepath.Join(h.home, ".local", "share", "moatly")
	old := AgentImage + ":aaaa000000000000"
	usedOn(t, state, day0.Add(-15*24*time.Hour), old)
	h.fake.replies["image ls --filter label=moatly.hash"] = "111111111111 " + old + "\n4ae4f005c6ba <none>:<none>\n"
	h.mustRun(Options{})
	if !h.fake.calledAfter("ps -a", "image rm "+old) || !h.fake.called("image rm 4ae4f005c6ba") {
		t.Errorf("calls = %q, want 終わったあとに古いイメージと名前の無い層を消す", h.fake.calls)
	}
}

func TestRun_イメージの片付けに失敗しても終了コードを変えず警告を1行出す(t *testing.T) {
	h := newTestHost(t)
	set := testSet()
	h.fake.replies["ps -a --format {{.Names}}"] = ProxyContainer(set) + "\n"
	h.fake.replies["container inspect --format "+inventoryFormat+" "+ProxyContainer(set)] = "|" + InternalNetwork(set)
	h.fake.fails["rm -f "+ProxyContainer(set)] = true
	h.fake.replies["image ls --filter label=moatly.hash"] = "4ae4f005c6ba <none>:<none>\n"
	h.fake.fails["image rm"] = true
	if err := h.run(Options{}); err != nil {
		t.Errorf("Run() error = %v, want nil（終了コードは 0 のまま）", err)
	}
	var warnings []string
	for _, l := range strings.Split(h.stderr.String(), "\n") {
		if strings.HasPrefix(l, "warning:") {
			warnings = append(warnings, l)
		}
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "remove image 4ae4f005c6ba") {
		t.Errorf("stderr = %q, want proxy とイメージの失敗をまとめた警告を 1 行", h.stderr.String())
	}
}
