package launch

// テストリスト（置き去りのエージェント: moatly の本体が kill -9 などで消え、コンテナだけが動き続けているもの）
//   [x] 起動のとき、エージェントのコンテナに、その moatly のリースの名前のラベルを付ける
//   [x] Down は、リースの持ち主がもういないエージェントを止め（rm -f）、Removed に (orphaned: its moatly is gone) を出す
//   [x] リースが生きているエージェントは止めない（最初から通った: 置き去りの判定を 1 つめのテストで書いたため）
//   [x] リースのラベルが無いエージェント（前の版で起動したもの）は止めない（同じテストで、最初から通った）
//   [x] 置き去りを止めたら、その組み合わせの proxy・ネットワーク・llm も、ほかに使う人がいなければ消える（組み合わせを 1 つに絞っていても）
//   [x] --dry-run では止めない（一覧には出す）（最初から通った: 消す・止めるは --dry-run を見る今の仕組みを通るため）
//   [x] 終了時の片付けで置き去りを止める
//   [x] moatly down で置き去りを止める
//   [x] 起動のとき、proxy などを作る前に置き去りを止める
//   W24（置き場所の違う moatly が互いのエージェントを止めていた）
//   [x] 起動のとき、エージェントのコンテナに置き場所の識別（StoreID）のラベルを付ける
//   [x] 置き場所の識別は、同じ置き場所なら同じ、違えば違う 12 桁の 16 進
//   [x] 置き場所の識別が違うエージェントは、自分の置き場所にリースが無くても止めない（その proxy・ネットワークも残す）
//   [x] 置き場所の識別のラベルが無いエージェント（前の版）は、リースのラベルがあっても止めない

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRun_エージェントのコンテナにリースの名前のラベルを付ける(t *testing.T) {
	h := newTestHost(t)
	state := filepath.Join(h.home, ".local", "share", "moatly")
	var leases []os.DirEntry
	h.onExec = func() { leases, _ = os.ReadDir(filepath.Join(state, "leases")) }
	args := h.mustRun(Options{})
	if len(leases) != 1 {
		t.Fatalf("leases = %v, want 1 つ", leases)
	}
	want := LeaseLabel + "=" + leases[0].Name()
	found := false
	for i, a := range args {
		found = found || (a == want && i > 0 && args[i-1] == "--label")
	}
	if !found || !strings.HasPrefix(want, "moatly.lease=") {
		t.Errorf("exec = %q, want --label %s", args, want)
	}
}

// testStore は、単体テストの Down が自分の置き場所の識別とするもの。
const testStore = "5t0re0000000"

// leasedBy は、エージェント name に、自分と同じ置き場所の識別とリースのラベル lease を付ける。
func (w *world) leasedBy(name, lease string) *world { return w.leasedFrom(name, lease, testStore) }

// leasedFrom は、エージェント name に、置き場所の識別 store とリースのラベル lease を付ける（inventoryFormat の 4 つめ・5 つめ）。
func (w *world) leasedFrom(name, lease, store string) *world {
	k := "container inspect --format " + inventoryFormat + " " + name
	v := strings.TrimSpace(w.f.replies[k])
	for strings.Count(v, "|") < 2 {
		v += "|"
	}
	w.f.replies[k] = v + "|" + lease + "|" + store + "\n"
	return w
}

// downAlive は、生きているリースの名前を alive にして Down を流す（自分の置き場所の識別は testStore）。
func (w *world) downAlive(only string, dry bool, alive ...string) (Report, error) {
	e := Ensurer{Eng: w.f, Store: testStore, Alive: func(l string) bool { return slices.Contains(alive, l) }}
	return e.Down(only, nil, dry)
}

func TestRun_エージェントのコンテナに置き場所の識別のラベルを付ける(t *testing.T) {
	h := newTestHost(t)
	state := filepath.Join(h.home, ".local", "share", "moatly")
	args := h.mustRun(Options{})
	want := StoreLabel + "=" + StoreID(state)
	found := false
	for i, a := range args {
		found = found || (a == want && i > 0 && args[i-1] == "--label")
	}
	if !found {
		t.Errorf("exec = %q, want --label %s", args, want)
	}
}

func TestStoreID_同じ置き場所なら同じで違えば違う12桁の16進(t *testing.T) {
	a, a2, b := StoreID("/x/moatly"), StoreID("/x/moatly/"), StoreID("/y/moatly")
	if a != a2 || a == b || len(a) != 12 || strings.Trim(a, "0123456789abcdef") != "" {
		t.Errorf("StoreID = %q, %q, %q, want 同じ置き場所は同じ・違えば違う 12 桁の 16 進", a, a2, b)
	}
}

func TestDown_置き場所の違うエージェントはリースが見えなくても止めずproxyとネットワークも残す(t *testing.T) {
	w := newWorld().
		container("moatly-agent-0ther000", "", InternalNetwork(setB)).leasedFrom("moatly-agent-0ther000", "333-elsewhere", "0ther5t0re00").
		container(ProxyContainer(setB), "", NetworkEgress, InternalNetwork(setB)).
		container(RelayName, "", NetworkEgress, InternalNetwork(setB)).
		networks(NetworkEgress, InternalNetwork(setB))
	r, err := w.downAlive("", false)
	if err != nil {
		t.Fatal(err)
	}
	if w.f.called("rm -f") || w.f.called("network rm") || len(r.Removed) != 0 {
		t.Errorf("calls = %q, Removed = %q, want 何も止めない・消さない", w.f.calls, names(r.Removed))
	}
}

func TestDown_置き場所の識別のラベルが無いエージェントはリースのラベルがあっても止めない(t *testing.T) {
	w := newWorld().
		container("moatly-agent-01dlease", "", InternalNetwork(setB)).leasedFrom("moatly-agent-01dlease", "444-gone", "").
		networks(InternalNetwork(setB))
	r, err := w.downAlive("", false)
	if err != nil {
		t.Fatal(err)
	}
	if w.f.called("rm -f") || len(r.Removed) != 0 {
		t.Errorf("calls = %q, Removed = %q, want 止めない", w.f.calls, names(r.Removed))
	}
}

func TestDown_リースの持ち主がいないエージェントを止めて置き去りと出す(t *testing.T) {
	w := newWorld().
		container("moatly-agent-0rphan00", "", InternalNetwork(setB)).leasedBy("moatly-agent-0rphan00", "111-gone").
		networks(InternalNetwork(setB))
	r, err := w.downAlive("", false)
	if err != nil {
		t.Fatal(err)
	}
	if !w.f.called("rm -f moatly-agent-0rphan00") {
		t.Errorf("calls = %q, want 置き去りを止める", w.f.calls)
	}
	if len(r.Removed) == 0 || r.Removed[0] != (Item{Kind: "container", Name: "moatly-agent-0rphan00", Note: "(orphaned: its moatly is gone)"}) {
		t.Errorf("Removed = %+v, want 先頭に置き去りのエージェント", r.Removed)
	}
}

func TestDown_リースが生きているエージェントとリースのラベルが無いエージェントは止めない(t *testing.T) {
	w := newWorld().
		container("moatly-agent-a1ive000", "", InternalNetwork(setA)).leasedBy("moatly-agent-a1ive000", "222-live").
		container("moatly-agent-01dver00", "", InternalNetwork(setB)).
		container(ProxyContainer(setA), "", InternalNetwork(setA)).
		container(ProxyContainer(setB), "", InternalNetwork(setB)).
		networks(InternalNetwork(setA), InternalNetwork(setB))
	r, err := w.downAlive("", false, "222-live")
	if err != nil {
		t.Fatal(err)
	}
	if w.f.called("rm -f moatly-agent-") || len(r.Removed) != 0 {
		t.Errorf("calls = %q, Removed = %q, want 何も止めない・消さない", w.f.calls, names(r.Removed))
	}
}

func TestDown_置き去りを止めたらその組み合わせのproxyとネットワークとllmも消える(t *testing.T) {
	w := newWorld().
		container("moatly-agent-0rphan00", "", InternalNetwork(setB)).leasedBy("moatly-agent-0rphan00", "111-gone").
		container(ProxyContainer(setB), "", NetworkEgress, InternalNetwork(setB)).
		container(RelayName, "", NetworkEgress, InternalNetwork(setB)).
		networks(NetworkEgress, InternalNetwork(setB))
	// 終了時の片付け（自分の組み合わせ A だけを見る）でも、置き去りの組み合わせ B を片付ける
	r, err := w.downAlive(setA, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"rm -f " + ProxyContainer(setB), "network rm " + InternalNetwork(setB), "rm -f " + RelayName, "network rm " + NetworkEgress} {
		if !w.f.calledAfter("rm -f moatly-agent-0rphan00", want) {
			t.Errorf("calls = %q, want 置き去りを止めたあとに %s", w.f.calls, want)
		}
	}
	if len(r.Kept) != 0 {
		t.Errorf("Kept = %q, want 空", names(r.Kept))
	}
}

func TestDown_dry_runでは置き去りを止めず一覧に出す(t *testing.T) {
	w := newWorld().
		container("moatly-agent-0rphan00", "", InternalNetwork(setB)).leasedBy("moatly-agent-0rphan00", "111-gone").
		networks(InternalNetwork(setB))
	r, err := w.downAlive("", true)
	if err != nil {
		t.Fatal(err)
	}
	if w.f.called("rm -f") || len(r.Removed) == 0 || r.Removed[0].Name != "moatly-agent-0rphan00" {
		t.Errorf("calls = %q, Removed = %q, want 止めずに一覧に出す", w.f.calls, names(r.Removed))
	}
}

// orphanIn は、偽物のランタイムに、テストのホストと同じ置き場所の、組み合わせ B の置き去りのエージェント
// （リースの持ち主がいない）を置く。
func orphanIn(h *testHost) {
	store := StoreID(filepath.Join(h.home, ".local", "share", "moatly"))
	h.fake.replies["ps -a --format {{.Names}}"] = "moatly-agent-0rphan00\n"
	h.fake.replies["container inspect --format "+inventoryFormat+" moatly-agent-0rphan00"] = "|" + InternalNetwork(setB) + "||111-gone|" + store + "\n"
}

func TestRun_終了時の片付けで置き去りを止める(t *testing.T) {
	h := newTestHost(t)
	h.onExec = func() { orphanIn(h) } // エージェントが動いているあいだに、ほかの moatly が kill -9 された
	h.mustRun(Options{})
	if !h.fake.called("rm -f moatly-agent-0rphan00") {
		t.Errorf("calls = %q, want 終わったときに置き去りを止める", h.fake.calls)
	}
}

func TestRunDown_置き去りを止める(t *testing.T) {
	h := newTestHost(t)
	orphanIn(h)
	var out strings.Builder
	if err := RunDown(DownOptions{}, h.host(), &out); err != nil {
		t.Fatal(err)
	}
	if !h.fake.called("rm -f moatly-agent-0rphan00") || !strings.Contains(out.String(), "  container  moatly-agent-0rphan00   (orphaned: its moatly is gone)\n") {
		t.Errorf("calls = %q, 出力 = %q", h.fake.calls, out.String())
	}
}

func TestRun_起動のときproxyなどを作る前に置き去りを止める(t *testing.T) {
	h := newTestHost(t)
	orphanIn(h)
	h.mustRun(Options{})
	if !h.fake.calledAfter("rm -f moatly-agent-0rphan00", "run -d") {
		t.Errorf("calls = %q, want proxy を作る前に置き去りを止める", h.fake.calls)
	}
}
