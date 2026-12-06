package launch

// テストリスト（PruneImages: エージェントが終わったときに、溜まったイメージを静かに片付ける。ランタイムは偽物）
//   [x] 14 日使っていない moatly-agent:<hash> を消し、13 日のものは残す
//   [x] 記録の無い moatly-agent:<hash> は今使ったとみなして記録し、消さない
//   [x] 名前の無い moatly のイメージ（<none>）を消す
//   [x] moatly-agent:latest・moatly-llm・moatly-proxy は古くても消さない
//   [x] moatly のコンテナが使っているイメージは、古くても・名前が無くても消さない
//   [x] 消したイメージと、もう無いイメージの記録は images.json から除く
//   [x] 消すのに失敗したらエラーを返し、ほかのものは続けて消す
//   [x] moatly- で始まらない名前のイメージは、ラベルがあっても消さない

import (
	"strings"
	"testing"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/runtime"
)

// imageList は、一覧の偽物の答え（「ID 名前」の行）を置く。
func (w *world) imageList(lines ...string) *world {
	w.f.replies[strings.Join(runtime.Podman{}.ImageListArgs(HashLabel), " ")] = strings.Join(lines, "\n") + "\n"
	return w
}

func (w *world) prune(dir string, now time.Time) error {
	return Ensurer{RT: runtime.Podman{}, Eng: w.f}.PruneImages(dir, now)
}

func usedOn(t *testing.T, dir string, at time.Time, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := RecordImageUse(dir, n, at); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPruneImages_14日使っていないエージェントのイメージを消し13日のものは残す(t *testing.T) {
	dir := t.TempDir()
	old, recent := AgentImage+":aaaa000000000000", AgentImage+":bbbb000000000000"
	usedOn(t, dir, day0, old)
	usedOn(t, dir, day0.Add(24*time.Hour), recent)
	w := newWorld().imageList("111111111111 "+old, "222222222222 "+recent)
	if err := w.prune(dir, day0.Add(14*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if !w.f.called("image rm " + old) {
		t.Errorf("calls = %q, want %s を消す", w.f.calls, old)
	}
	if w.f.called("image rm " + recent) {
		t.Errorf("calls = %q, want 13 日の %s は残す", w.f.calls, recent)
	}
}

func TestPruneImages_記録の無いイメージは今使ったとみなして記録し消さない(t *testing.T) {
	dir := t.TempDir()
	img := AgentImage + ":cccc000000000000"
	w := newWorld().imageList("333333333333 " + img)
	if err := w.prune(dir, day0); err != nil {
		t.Fatal(err)
	}
	if w.f.called("image rm") {
		t.Errorf("calls = %q, want 消さない", w.f.calls)
	}
	if got := LoadImageUsage(dir)[img]; !got.Equal(day0) {
		t.Errorf("記録 = %v, want %v（今日から数える）", got, day0)
	}
}

func TestPruneImages_名前の無いmoatlyのイメージを消す(t *testing.T) {
	dir := t.TempDir()
	w := newWorld().imageList("4ae4f005c6ba <none>:<none>")
	if err := w.prune(dir, day0); err != nil {
		t.Fatal(err)
	}
	if !w.f.called("image rm 4ae4f005c6ba") {
		t.Errorf("calls = %q, want 名前の無いイメージを ID で消す", w.f.calls)
	}
	if _, ok := LoadImageUsage(dir)["<none>:<none>"]; ok {
		t.Errorf("名前の無いイメージを記録した")
	}
}

func TestPruneImages_土台のイメージとmoatlyでない名前のイメージは古くても消さない(t *testing.T) {
	dir := t.TempDir()
	keep := []string{AgentImage + ":latest", RelayImage + ":latest", ProxyImage + ":latest", "localhost/mytools:1a2b3c"}
	usedOn(t, dir, day0, keep...)
	w := newWorld().imageList("111111111111 "+keep[0], "222222222222 "+keep[1], "333333333333 "+keep[2], "444444444444 "+keep[3])
	if err := w.prune(dir, day0.Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if w.f.called("image rm") {
		t.Errorf("calls = %q, want 土台のイメージとほかのイメージは消さない", w.f.calls)
	}
}

// uses は、コンテナ name が使うイメージの ID（container inspect の .Image。長い形）を置く。
func (w *world) uses(name, imageID string) *world {
	k := "container inspect --format " + inventoryFormat + " " + name
	w.f.replies[k] = strings.TrimSpace(w.f.replies[k]) + "|" + imageID + "\n"
	return w
}

func TestPruneImages_moatlyのコンテナが使っているイメージは消さない(t *testing.T) {
	dir := t.TempDir()
	old := AgentImage + ":aaaa000000000000"
	usedOn(t, dir, day0, old)
	w := newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).uses("moatly-agent-1", "111111111111"+strings.Repeat("0", 52)).
		container(ProxyContainer(setA), "", InternalNetwork(setA)).uses(ProxyContainer(setA), "sha256:4ae4f005c6ba"+strings.Repeat("0", 52)).
		imageList("111111111111 "+old, "4ae4f005c6ba <none>:<none>")
	if err := w.prune(dir, day0.Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if w.f.called("image rm") {
		t.Errorf("calls = %q, want 使われているイメージは消さない", w.f.calls)
	}
}

func TestPruneImages_消したイメージともう無いイメージの記録を除く(t *testing.T) {
	dir := t.TempDir()
	old, gone, kept := AgentImage+":aaaa000000000000", AgentImage+":dddd000000000000", AgentImage+":bbbb000000000000"
	usedOn(t, dir, day0, old, gone)
	usedOn(t, dir, day0.Add(10*24*time.Hour), kept)
	w := newWorld().imageList("111111111111 "+old, "222222222222 "+kept)
	if err := w.prune(dir, day0.Add(14*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	u := LoadImageUsage(dir)
	if _, ok := u[old]; ok {
		t.Errorf("記録 = %v, want 消した %s を除く", u, old)
	}
	if _, ok := u[gone]; ok {
		t.Errorf("記録 = %v, want もう無い %s を除く", u, gone)
	}
	if _, ok := u[kept]; !ok {
		t.Errorf("記録 = %v, want 残した %s は残す", u, kept)
	}
}

func TestPruneImages_消すのに失敗したらエラーを返しほかのものは続けて消す(t *testing.T) {
	dir := t.TempDir()
	a, b := AgentImage+":aaaa000000000000", AgentImage+":bbbb000000000000"
	usedOn(t, dir, day0, a, b)
	w := newWorld().imageList("111111111111 "+a, "4ae4f005c6ba <none>:<none>", "222222222222 "+b)
	w.f.fails["image rm "+a] = true
	err := w.prune(dir, day0.Add(20*24*time.Hour))
	if err == nil || !strings.Contains(err.Error(), a) {
		t.Errorf("err = %v, want 消せなかった %s を含むエラー", err, a)
	}
	if !w.f.called("image rm 4ae4f005c6ba") || !w.f.called("image rm "+b) {
		t.Errorf("calls = %q, want ほかのものは続けて消す", w.f.calls)
	}
	if _, ok := LoadImageUsage(dir)[a]; !ok {
		t.Errorf("消せなかった %s の記録を除いた", a)
	}
}
