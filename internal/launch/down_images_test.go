package launch

// テストリスト（DownImages: moatly down --images。使われていない moatly のイメージを土台ごと全部消す。ランタイムは偽物）
//   [x] moatly-agent:<hash>・:latest・moatly-llm・moatly-proxy と名前の無い moatly の層を、この順で消して Removed に出す
//   [x] moatly- で始まらない名前のイメージは、ラベルがあっても消さず、出さない
//   [x] 動いているエージェント（と残した proxy・llm）が使っているイメージは消さず、Kept に出す
//   [x] 残した後ろの中継（moatly-llmup-<hash>）だけが使うイメージも消さない
//   [x] --dry-run は何も消さない。down で消すはずのコンテナが使うイメージは、消す一覧に入れる
//   [x] moatly-agent:<hash> の行に、ラベルのプロファイルの名前を出す。ラベルが無ければ名前だけ
//   [x] 名前の無い層は ID で出し、(untagged) を添える
//   [x] 消すのに失敗したら、エラーを返し、消せたものだけを Removed に出す
//   [x] 表示の最後の 2 行は、イメージを作り直すこと（インターネットが要る）と、履歴と設定に触らないこと

import (
	"slices"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/runtime"
)

func (w *world) downImages(r Report, dry bool) (Report, error) {
	return Ensurer{RT: runtime.Podman{}, Eng: w.f}.DownImages(r, dry)
}

func TestDownImages_使われていないmoatlyのイメージを土台ごと全部消す(t *testing.T) {
	w := newWorld().imageList(
		"91f235ecbe8a "+AgentImage+":latest",
		"4ae4f005c6ba <none>:<none>",
		"b0180af5ad11 "+RelayImage+":latest",
		"16323e06fdc4 "+AgentImage+":fee146235f0945d6",
		"1067ce066292 "+ProxyImage+":latest",
	)
	r, err := w.downImages(Report{}, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"image " + AgentImage + ":fee146235f0945d6",
		"image " + AgentImage + ":latest",
		"image " + RelayImage + ":latest",
		"image " + ProxyImage + ":latest",
		"image 4ae4f005c6ba",
	}
	if !slices.Equal(names(r.Removed), want) {
		t.Errorf("Removed = %q, want %q", names(r.Removed), want)
	}
	for _, ref := range []string{AgentImage + ":fee146235f0945d6", AgentImage + ":latest", RelayImage + ":latest", ProxyImage + ":latest", "4ae4f005c6ba"} {
		if !w.f.called("image rm " + ref) {
			t.Errorf("calls = %q, want %s を消す", w.f.calls, ref)
		}
	}
}

func TestDownImages_moatlyで始まらない名前のイメージはラベルがあっても消さず出さない(t *testing.T) {
	w := newWorld().imageList("444444444444 localhost/mytools:1a2b3c")
	r, err := w.downImages(Report{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if w.f.called("image rm") || len(r.Removed)+len(r.Kept) != 0 {
		t.Errorf("calls = %q, Removed = %q, Kept = %q, want 触らない", w.f.calls, names(r.Removed), names(r.Kept))
	}
}

func TestDownImages_動いているエージェントと残したコンテナが使うイメージは消さずKeptに出す(t *testing.T) {
	w := newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).uses("moatly-agent-1", "16323e06fdc4"+strings.Repeat("0", 52)).
		container(RelayName, "", NetworkEgress, InternalNetwork(setA)).uses(RelayName, "b0180af5ad11"+strings.Repeat("0", 52)).
		imageList(
			"16323e06fdc4 "+AgentImage+":fee146235f0945d6",
			"91f235ecbe8a "+AgentImage+":latest",
			"b0180af5ad11 "+RelayImage+":latest",
		)
	r, err := w.downImages(Report{Kept: []Item{{Kind: "container", Name: RelayName}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	wantKept := []string{"container " + RelayName, "image " + AgentImage + ":fee146235f0945d6", "image " + RelayImage + ":latest"}
	if !slices.Equal(names(r.Kept), wantKept) || !slices.Equal(names(r.Removed), []string{"image " + AgentImage + ":latest"}) {
		t.Errorf("Removed = %q, Kept = %q, want Kept %q", names(r.Removed), names(r.Kept), wantKept)
	}
	if w.f.called("image rm "+AgentImage+":fee146235f0945d6") || w.f.called("image rm "+RelayImage) {
		t.Errorf("calls = %q, want 使われているイメージは消さない", w.f.calls)
	}
}

func TestDownImages_dry_runは何も消さずdownで消すコンテナのイメージは消す一覧に入れる(t *testing.T) {
	w := newWorld().
		container(ProxyContainer(setB), "", NetworkEgress, InternalNetwork(setB)).uses(ProxyContainer(setB), "1067ce066292"+strings.Repeat("0", 52)).
		imageList("1067ce066292 " + ProxyImage + ":latest")
	in := Report{DryRun: true, Removed: []Item{{Kind: "container", Name: ProxyContainer(setB)}}}
	r, err := w.downImages(in, true)
	if err != nil {
		t.Fatal(err)
	}
	if w.f.called("image rm") {
		t.Errorf("calls = %q, want 何も消さない", w.f.calls)
	}
	want := []string{"container " + ProxyContainer(setB), "image " + ProxyImage + ":latest"}
	if !slices.Equal(names(r.Removed), want) || len(r.Kept) != 0 {
		t.Errorf("Removed = %q, Kept = %q, want Removed %q", names(r.Removed), names(r.Kept), want)
	}
}

func TestDownImages_重ねたイメージの行にラベルのプロファイルの名前を出す(t *testing.T) {
	withLabel, without := AgentImage+":fee146235f0945d6", AgentImage+":169f9d8fc147d541"
	w := newWorld().imageList("16323e06fdc4 "+withLabel, "40159524ea02 "+without, "91f235ecbe8a "+AgentImage+":latest")
	w.f.replies[strings.Join(runtime.Podman{}.ImageLabelArgs(withLabel, ProfilesLabel), " ")] = "redhat,net\n"
	r, err := w.downImages(Report{}, true)
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, it := range r.Removed {
		notes = append(notes, it.Name+" "+it.Note)
	}
	want := []string{without + " ", withLabel + " (profiles: redhat, net)", AgentImage + ":latest "}
	if !slices.Equal(notes, want) {
		t.Errorf("行 = %q, want %q", notes, want)
	}
}

func TestDownImages_名前の無い層はIDで出しuntaggedを添える(t *testing.T) {
	w := newWorld().imageList("4ae4f005c6ba <none>:<none>")
	r, err := w.downImages(Report{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Removed) != 1 || r.Removed[0].Name != "4ae4f005c6ba" || r.Removed[0].Note != "(untagged)" {
		t.Errorf("Removed = %+v, want 4ae4f005c6ba (untagged)", r.Removed)
	}
}

func TestDownImages_消すのに失敗したらエラーを返し消せたものだけを出す(t *testing.T) {
	w := newWorld().imageList("91f235ecbe8a "+AgentImage+":latest", "b0180af5ad11 "+RelayImage+":latest")
	w.f.fails["image rm "+AgentImage] = true
	r, err := w.downImages(Report{}, false)
	if err == nil || !strings.Contains(err.Error(), AgentImage+":latest") {
		t.Errorf("err = %v, want 消せなかったイメージの名前を含むエラー", err)
	}
	if !slices.Equal(names(r.Removed), []string{"image " + RelayImage + ":latest"}) {
		t.Errorf("Removed = %q, want 消せた llm だけ", names(r.Removed))
	}
}

func TestDownImages_表示の最後の2行はイメージを作り直すことと履歴と設定に触らないこと(t *testing.T) {
	w := newWorld().imageList("b0180af5ad11 " + RelayImage + ":latest")
	in := Report{Removed: []Item{{Kind: "container", Name: ProxyContainer("e3b0c44298fc"), Note: "(no profile)"}}}
	r, err := w.downImages(in, false)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	r.Write(&out)
	want := "Removed:\n" +
		"  container  moatly-proxy-e3b0c44298fc   (no profile)\n" +
		"  image      localhost/moatly-llm:latest\n" +
		"Images are rebuilt on the next run (needs the internet).\n" +
		"Conversation history and settings are not touched.\n"
	if out.String() != want {
		t.Errorf("出力 =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestDownImages_残した後ろの中継だけが使うイメージも消さない(t *testing.T) {
	back := RelayBackContainer("111111111111")
	w := newWorld().
		container(back, "", NetworkEgress).uses(back, "b0180af5ad11"+strings.Repeat("0", 52)).
		imageList("b0180af5ad11 <none>:<none>")
	r, err := w.downImages(Report{Kept: []Item{{Kind: "container", Name: back}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if w.f.called("image rm b0180af5ad11") || !slices.Contains(names(r.Kept), "image b0180af5ad11") {
		t.Errorf("calls = %q, Kept = %q, want 後ろの中継が使うイメージは消さない", w.f.calls, names(r.Kept))
	}
}
