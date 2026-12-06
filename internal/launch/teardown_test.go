package launch

// テストリスト（Down: 使われていない proxy・ネットワーク・llm だけを消す。ランタイムは偽物）
//   [x] 使われていない proxy と内側のネットワークを消し、動いているエージェントが使うものは残す
//   [x] llm は、使われている内側のネットワークが 1 つでもあれば残し、消すネットワークからは外す
//   [x] どれも使われていなければ llm と moatly-egress も消す
//   [x] リース（起動の途中・動いている moatly）のある組み合わせは使われているとみなす
//   [x] --dry-run は一覧だけ作り、何も消さない
//   [x] 組み合わせを 1 つ指定したら（終了したときの片付け）、その組み合わせと llm・egress だけを見る
//   [x] 前の版の moatly-proxy・moatly-internal も、使われていなければ消す
//   [x] proxy の行に、プロファイルの名前（なければ no profile）を出す
//   [x] 消すのに失敗したら、エラーを返し、消せたものだけを Removed に出す
//   [x] 表示の形（Removed / Kept / 最後の 1 行）
//   [x] 中継（moatly-llm-<hash>）は複数ありうる。それぞれ、つながる内側のネットワークが使われていれば残し、そうでなければ消す
//   [x] ほかの中継のネットワークが使われていても、自分のネットワークが使われていない中継は消す
//   [x] 残す中継は、消すネットワークから外してから、ネットワークを消す
//   [x] 前の版の moatly-llm も、つながるネットワークが使われていなければ消す
//   [x] 前の中継を消すなら、同じハッシュの後ろの中継（moatly-llmup-<hash>）とソケットのボリューム（moatly-llmsock-<hash>）も消す。後ろの中継を先に、ボリュームはそのあと
//   [x] 前の中継を残すなら、後ろの中継とボリュームも残す
//   [x] 前の中継の無い後ろの中継・ボリューム（作る途中で止まったものなど）は消す

import (
	"slices"
	"strings"
	"testing"
)

// world は、偽物のランタイムに、コンテナとネットワークがある状態を答えさせる。
type world struct {
	f          *fakeEngine
	containers []string
}

func newWorld() *world { return &world{f: newFake()} }

// container は、コンテナ name（ラベルの profiles と、つながっているネットワーク）を置く。
func (w *world) container(name, profiles string, networks ...string) *world {
	w.containers = append(w.containers, name)
	w.f.replies["container inspect --format "+inventoryFormat+" "+name] = profiles + "|" + strings.Join(networks, " ") + " \n"
	w.f.replies["ps -a --format {{.Names}}"] = strings.Join(w.containers, "\n") + "\n"
	return w
}

func (w *world) volumes(names ...string) *world {
	w.f.replies["volume ls --format {{.Name}}"] = strings.Join(append(names, "other-volume"), "\n") + "\n"
	return w
}

func (w *world) networks(names ...string) *world {
	w.f.replies["network ls --format {{.Name}}"] = strings.Join(append(names, "podman"), "\n") + "\n"
	return w
}

func (w *world) down(only string, leased []string, dry bool) (Report, error) {
	return Ensurer{Eng: w.f}.Down(only, leased, dry)
}

func names(items []Item) []string {
	var s []string
	for _, it := range items {
		s = append(s, it.Kind+" "+it.Name)
	}
	return s
}

const (
	setA = "0000aaaa0000"
	setB = "3f2a9c1e0000"
)

func TestDown_使われていないproxyとネットワークを消し使われているものは残す(t *testing.T) {
	w := newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).
		container(ProxyContainer(setA), "", NetworkEgress, InternalNetwork(setA)).
		container(ProxyContainer(setB), "redhat", NetworkEgress, InternalNetwork(setB)).
		container(RelayName, "", NetworkEgress, InternalNetwork(setA), InternalNetwork(setB)).
		networks(NetworkEgress, InternalNetwork(setA), InternalNetwork(setB))
	r, err := w.down("", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	wantRemoved := []string{"container " + ProxyContainer(setB), "network " + InternalNetwork(setB)}
	wantKept := []string{"container " + ProxyContainer(setA), "network " + InternalNetwork(setA), "container " + RelayName, "network " + NetworkEgress}
	if !slices.Equal(names(r.Removed), wantRemoved) || !slices.Equal(names(r.Kept), wantKept) {
		t.Errorf("Removed = %q, Kept = %q, want %q, %q", names(r.Removed), names(r.Kept), wantRemoved, wantKept)
	}
	if !w.f.called("rm -f "+ProxyContainer(setB)) || !w.f.called("network rm "+InternalNetwork(setB)) {
		t.Errorf("calls = %q, want B の proxy とネットワークを消す", w.f.calls)
	}
	if w.f.called("rm -f "+ProxyContainer(setA)) || w.f.called("network rm "+InternalNetwork(setA)) || w.f.called("rm -f "+RelayName) {
		t.Errorf("calls = %q, want 使われているものは消さない", w.f.calls)
	}
}

func TestDown_llmを残すときは消すネットワークから外す(t *testing.T) {
	w := newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).
		container(ProxyContainer(setA), "", NetworkEgress, InternalNetwork(setA)).
		container(ProxyContainer(setB), "", NetworkEgress, InternalNetwork(setB)).
		container(RelayName, "", NetworkEgress, InternalNetwork(setA), InternalNetwork(setB)).
		networks(NetworkEgress, InternalNetwork(setA), InternalNetwork(setB))
	if _, err := w.down("", nil, false); err != nil {
		t.Fatal(err)
	}
	disc, rm := -1, -1
	for i, c := range w.f.calls {
		switch strings.Join(c, " ") {
		case "network disconnect " + InternalNetwork(setB) + " " + RelayName:
			disc = i
		case "network rm " + InternalNetwork(setB):
			rm = i
		}
	}
	if disc < 0 || rm < disc {
		t.Errorf("calls = %q, want B のネットワークから llm を外してから消す", w.f.calls)
	}
	if w.f.called("network disconnect " + InternalNetwork(setA)) {
		t.Errorf("calls = %q, want 使われているネットワークからは外さない", w.f.calls)
	}
}

func TestDown_どれも使われていなければllmとegressも消す(t *testing.T) {
	w := newWorld().
		container(ProxyContainer(setA), "", NetworkEgress, InternalNetwork(setA)).
		container(RelayName, "", NetworkEgress, InternalNetwork(setA)).
		networks(NetworkEgress, InternalNetwork(setA))
	r, err := w.down("", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"container " + ProxyContainer(setA), "network " + InternalNetwork(setA), "container " + RelayName, "network " + NetworkEgress}
	if !slices.Equal(names(r.Removed), want) || len(r.Kept) != 0 {
		t.Errorf("Removed = %q, Kept = %q, want %q", names(r.Removed), names(r.Kept), want)
	}
	rmLLM, rmNet := -1, -1
	for i, c := range w.f.calls {
		switch strings.Join(c, " ") {
		case "rm -f " + RelayName:
			rmLLM = i
		case "network rm " + InternalNetwork(setA):
			rmNet = i
		}
	}
	if rmLLM < 0 || rmNet < rmLLM {
		t.Errorf("calls = %q, want llm を消してからネットワークを消す", w.f.calls)
	}
}

func TestDown_リースのある組み合わせは使われているとみなす(t *testing.T) {
	w := newWorld().
		container(ProxyContainer(setB), "", NetworkEgress, InternalNetwork(setB)).
		container(RelayName, "", NetworkEgress, InternalNetwork(setB)).
		networks(NetworkEgress, InternalNetwork(setB))
	r, err := w.down("", []string{setB}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Removed) != 0 || w.f.called("rm") || w.f.called("network rm") {
		t.Errorf("Removed = %q, calls = %q, want 何も消さない", names(r.Removed), w.f.calls)
	}
}

func TestDown_dry_runは一覧だけ作り何も消さない(t *testing.T) {
	w := newWorld().
		container(ProxyContainer(setA), "", NetworkEgress, InternalNetwork(setA)).
		container(RelayName, "", NetworkEgress, InternalNetwork(setA)).
		networks(NetworkEgress, InternalNetwork(setA))
	r, err := w.down("", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if !r.DryRun || len(r.Removed) != 4 {
		t.Errorf("Report = %+v, want DryRun で 4 つを消す予定", r)
	}
	for _, c := range w.f.calls {
		if c[0] == "rm" || (c[0] == "network" && (c[1] == "rm" || c[1] == "disconnect")) {
			t.Errorf("calls = %q, want 何も消さない", w.f.calls)
		}
	}
}

func TestDown_組み合わせを指定したらその組み合わせとllmとegressだけを見る(t *testing.T) {
	w := newWorld().
		container(ProxyContainer(setA), "", NetworkEgress, InternalNetwork(setA)).
		container(ProxyContainer(setB), "", NetworkEgress, InternalNetwork(setB)).
		container(RelayName, "", NetworkEgress, InternalNetwork(setA), InternalNetwork(setB)).
		networks(NetworkEgress, InternalNetwork(setA), InternalNetwork(setB))
	r, err := w.down(setB, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if w.f.called("rm -f "+ProxyContainer(setA)) || w.f.called("network rm "+InternalNetwork(setA)) {
		t.Errorf("calls = %q, want ほかの組み合わせには触らない", w.f.calls)
	}
	if w.f.called("network rm " + NetworkEgress) {
		t.Errorf("calls = %q, want ほかの proxy がつながる egress は消さない", w.f.calls)
	}
	want := []string{"container " + ProxyContainer(setB), "network " + InternalNetwork(setB), "container " + RelayName}
	if !slices.Equal(names(r.Removed), want) {
		t.Errorf("Removed = %q, want %q", names(r.Removed), want)
	}

	// ほかの組み合わせがエージェントに使われていれば、llm は残す
	w = newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).
		container(ProxyContainer(setB), "", NetworkEgress, InternalNetwork(setB)).
		container(RelayName, "", NetworkEgress, InternalNetwork(setA), InternalNetwork(setB)).
		networks(NetworkEgress, InternalNetwork(setA), InternalNetwork(setB))
	if _, err := w.down(setB, nil, false); err != nil {
		t.Fatal(err)
	}
	if w.f.called("rm -f " + RelayName) {
		t.Errorf("calls = %q, want A が使う llm は残す", w.f.calls)
	}
}

func TestDown_前の版のmoatly_proxyとmoatly_internalも使われていなければ消す(t *testing.T) {
	w := newWorld().
		container("moatly-proxy", "", NetworkEgress, "moatly-internal").
		container(RelayName, "", NetworkEgress, "moatly-internal").
		networks(NetworkEgress, "moatly-internal")
	r, err := w.down("", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"container moatly-proxy", "network moatly-internal", "container " + RelayName, "network " + NetworkEgress}
	if !slices.Equal(names(r.Removed), want) {
		t.Errorf("Removed = %q, want %q", names(r.Removed), want)
	}

	// 前の版のエージェントが動いていれば残す
	w = newWorld().
		container("moatly-agent-old", "", "moatly-internal").
		container("moatly-proxy", "", NetworkEgress, "moatly-internal").
		container(RelayName, "", NetworkEgress, "moatly-internal").
		networks(NetworkEgress, "moatly-internal")
	r, _ = w.down("", nil, false)
	if len(r.Removed) != 0 {
		t.Errorf("Removed = %q, want 何も消さない", names(r.Removed))
	}
}

func TestDown_proxyの行にプロファイルの名前を出す(t *testing.T) {
	w := newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).
		container(ProxyContainer(setA), "", NetworkEgress, InternalNetwork(setA)).
		container(ProxyContainer(setB), "redhat,docs", NetworkEgress, InternalNetwork(setB)).
		networks(NetworkEgress, InternalNetwork(setA), InternalNetwork(setB))
	r, _ := w.down("", nil, true)
	if r.Removed[0].Note != "(profiles: redhat, docs)" || r.Kept[0].Note != "(no profile)" || r.Removed[1].Note != "" {
		t.Errorf("Removed = %+v, Kept = %+v", r.Removed, r.Kept)
	}
}

func TestDown_消すのに失敗したらエラーを返し消せたものだけを出す(t *testing.T) {
	w := newWorld().
		container(ProxyContainer(setA), "", NetworkEgress, InternalNetwork(setA)).
		networks(InternalNetwork(setA))
	w.f.fails["network rm "+InternalNetwork(setA)] = true
	r, err := w.down("", nil, false)
	if err == nil || !strings.Contains(err.Error(), InternalNetwork(setA)) {
		t.Errorf("Down() error = %v, want 消せなかったネットワークの名前", err)
	}
	if want := []string{"container " + ProxyContainer(setA)}; !slices.Equal(names(r.Removed), want) {
		t.Errorf("Removed = %q, want %q", names(r.Removed), want)
	}
}

func TestReport_表示の形(t *testing.T) {
	r := Report{
		Removed: []Item{
			{Kind: "container", Name: "moatly-proxy-3f2a9c1e0000", Note: "(profiles: redhat)"},
			{Kind: "network", Name: "moatly-internal-3f2a9c1e0000"},
			{Kind: "container", Name: "moatly-llm"},
		},
		Kept: []Item{
			{Kind: "container", Name: "moatly-proxy-0000aaaa0000", Note: "(no profile)"},
			{Kind: "network", Name: "moatly-internal-0000aaaa0000"},
		},
	}
	var b strings.Builder
	r.Write(&b)
	want := `Removed:
  container  moatly-proxy-3f2a9c1e0000   (profiles: redhat)
  network    moatly-internal-3f2a9c1e0000
  container  moatly-llm
Kept (in use by a running agent):
  container  moatly-proxy-0000aaaa0000   (no profile)
  network    moatly-internal-0000aaaa0000
Images, conversation history and settings are not touched.
`
	if b.String() != want {
		t.Errorf("出力 =\n%s\nwant\n%s", b.String(), want)
	}
}

func TestReport_dry_runと何も無いときの表示(t *testing.T) {
	var b strings.Builder
	Report{DryRun: true, Removed: []Item{{Kind: "network", Name: "moatly-egress"}}}.Write(&b)
	want := "Would remove (dry run, nothing is removed):\n  network    moatly-egress\nImages, conversation history and settings are not touched.\n"
	if b.String() != want {
		t.Errorf("出力 = %q, want %q", b.String(), want)
	}
	b.Reset()
	Report{}.Write(&b)
	if want := "Nothing to remove.\nImages, conversation history and settings are not touched.\n"; b.String() != want {
		t.Errorf("出力 = %q, want %q", b.String(), want)
	}
}

func TestDown_中継はそれぞれつながるネットワークが使われていれば残しそうでなければ消す(t *testing.T) {
	r1, r2, r3 := RelayContainer("111111111111"), RelayContainer("222222222222"), RelayContainer("333333333333")
	setC := "cccccccc0000"
	w := newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).
		container(ProxyContainer(setA), "", NetworkEgress, InternalNetwork(setA)).
		container(ProxyContainer(setB), "", NetworkEgress, InternalNetwork(setB)).
		container(ProxyContainer(setC), "", NetworkEgress, InternalNetwork(setC)).
		container(r1, "", NetworkEgress, InternalNetwork(setA), InternalNetwork(setB)).
		container(r2, "", NetworkEgress, InternalNetwork(setB)).
		container(r3, "", NetworkEgress, InternalNetwork(setC)).
		container(RelayName, "", NetworkEgress, "moatly-internal").
		networks(NetworkEgress, InternalNetwork(setA), InternalNetwork(setB), InternalNetwork(setC), "moatly-internal")
	r, err := w.down("", []string{setC}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{r2, RelayName} {
		if !slices.Contains(names(r.Removed), "container "+gone) || !w.f.called("rm -f "+gone) {
			t.Errorf("Removed = %q, want %s を消す", names(r.Removed), gone)
		}
	}
	for _, kept := range []string{r1, r3} {
		if !slices.Contains(names(r.Kept), "container "+kept) || w.f.called("rm -f "+kept) {
			t.Errorf("Kept = %q, want %s を残す（A・リースのある C が使う）", names(r.Kept), kept)
		}
	}
	disc, rm := -1, -1
	for i, c := range w.f.calls {
		switch strings.Join(c, " ") {
		case "network disconnect " + InternalNetwork(setB) + " " + r1:
			disc = i
		case "network rm " + InternalNetwork(setB):
			rm = i
		}
	}
	if disc < 0 || rm < disc {
		t.Errorf("calls = %q, want 残す中継を B のネットワークから外してから消す", w.f.calls)
	}
	if w.f.called("network disconnect " + InternalNetwork(setA)) {
		t.Errorf("calls = %q, want 使われているネットワークからは外さない", w.f.calls)
	}
}

func TestDown_前の中継と一緒に後ろの中継とソケットのボリュームを消し残すなら残す(t *testing.T) {
	kept, gone, lone := "111111111111", "222222222222", "444444444444"
	w := newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).
		container(RelayContainer(kept), "", InternalNetwork(setA)).
		container(RelayContainer(gone), "", InternalNetwork(setB)).
		container(RelayBackContainer(kept), "", NetworkEgress).
		container(RelayBackContainer(gone), "", NetworkEgress).
		container(RelayBackContainer(lone), "").
		volumes(RelaySocketVolume(kept), RelaySocketVolume(gone), RelaySocketVolume(lone)).
		networks(NetworkEgress, InternalNetwork(setA), InternalNetwork(setB))
	r, err := w.down("", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{gone, lone} {
		for _, want := range []string{"container " + RelayBackContainer(h), "volume " + RelaySocketVolume(h)} {
			if !slices.Contains(names(r.Removed), want) {
				t.Errorf("Removed = %q, want %s", names(r.Removed), want)
			}
		}
		if !w.f.calledAfter("rm -f "+RelayBackContainer(h), "volume rm "+RelaySocketVolume(h)) {
			t.Errorf("calls = %q, want 後ろの中継を消してからボリュームを消す（%s）", w.f.calls, h)
		}
	}
	for _, want := range []string{"container " + RelayBackContainer(kept), "volume " + RelaySocketVolume(kept)} {
		if !slices.Contains(names(r.Kept), want) {
			t.Errorf("Kept = %q, want %s", names(r.Kept), want)
		}
	}
	if w.f.called("rm -f "+RelayBackContainer(kept)) || w.f.called("volume rm "+RelaySocketVolume(kept)) || w.f.called("volume rm other-volume") {
		t.Errorf("calls = %q, want 使われている中継のものと、moatly のものでないボリュームは消さない", w.f.calls)
	}
}
