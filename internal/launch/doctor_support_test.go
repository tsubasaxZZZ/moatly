package launch

// テストリスト（doctor からも使う公開の部品）
//   [x] エージェントの名前 doctor は予約された名前として拒む（自作の定義があっても）
//   [x] 予約されていない名前は、今までどおり定義を読む（agent.Load にそのまま渡すだけなので、テストは書かない）
//   [x] DataDir: XDG_DATA_HOME が絶対パスならその下、なければ ~/.local/share/moatly
//   [x] KeyPath: <置き場所>/llm/key（LLM のキーだけを入れるフォルダ。後ろの中継はこのフォルダをマウントする）
//   [x] ImagesStatus: 3 つのイメージのラベルが定義のハッシュと合えば Ready
//   [x] ImagesStatus: どのイメージも無ければ Missing
//   [x] ImagesStatus: ラベルが違うものがあれば Stale
//   [x] ImagesStatus: プロファイルで重ねるイメージも見る（無ければ Stale）
//   [x] ImagesStatus: ビルドも作成もしない（Output で inspect するだけ）

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tsubasaxZZZ/moatly/internal/runtime"
)

func TestLoadAgent_doctorは予約された名前として拒む(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "doctor.yaml"), []byte("name: doctor\ncommand: [sh]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadAgent(dir, "doctor")
	if err == nil || !strings.Contains(err.Error(), "reserved name") {
		t.Errorf("LoadAgent(doctor) error = %v, want reserved name", err)
	}
}

func TestDataDir_XDG_DATA_HOMEが絶対パスならその下(t *testing.T) {
	env := map[string]string{"XDG_DATA_HOME": "/x/data"}
	if got := DataDir(func(k string) string { return env[k] }, "/home/u"); got != "/x/data/moatly" {
		t.Errorf("DataDir = %q", got)
	}
	if got := DataDir(func(string) string { return "" }, "/home/u"); got != "/home/u/.local/share/moatly" {
		t.Errorf("DataDir = %q", got)
	}
}

func TestKeyPath_置き場所のllmの下のkey(t *testing.T) {
	if got := KeyPath("/d/moatly"); got != "/d/moatly/llm/key" {
		t.Errorf("KeyPath = %q", got)
	}
}

// threeDefs は、3 つのイメージ（proxy・llm・agent）の定義。
var threeDefs = fstest.MapFS{
	"proxy/Containerfile": {Data: []byte("FROM p")},
	"llm/Containerfile":   {Data: []byte("FROM l")},
	"agent/Containerfile": {Data: []byte("FROM a")},
}

// labelReply は、イメージ tag のハッシュのラベルを読む命令の先頭。
func labelReply(tag string) string {
	return strings.Join(runtime.Podman{}.ImageLabelArgs(tag, HashLabel), " ")
}

// builtImages は、3 つのイメージが今の定義で作られている偽物。
func builtImages(t *testing.T) *fakeEngine {
	t.Helper()
	f := newFake()
	for _, img := range []struct{ tag, dir string }{{ProxyImage, "proxy"}, {RelayImage, "llm"}, {AgentImage, "agent"}} {
		h, err := DefinitionHash(threeDefs, img.dir)
		if err != nil {
			t.Fatal(err)
		}
		f.replies[labelReply(img.tag)] = h + "\n"
	}
	return f
}

func TestImagesStatus_3つのイメージが定義のハッシュと合えばReady(t *testing.T) {
	f := builtImages(t)
	e := Ensurer{RT: runtime.Podman{}, Eng: f, Defs: threeDefs}
	got, err := e.ImagesStatus(ProfileLayers{})
	if err != nil || got != ImagesReady {
		t.Errorf("ImagesStatus = %v, %v, want Ready", got, err)
	}
}

func TestImagesStatus_どのイメージも無ければMissing(t *testing.T) {
	f := newFake()
	f.fails["image inspect"] = true
	e := Ensurer{RT: runtime.Podman{}, Eng: f, Defs: threeDefs}
	got, err := e.ImagesStatus(ProfileLayers{})
	if err != nil || got != ImagesMissing {
		t.Errorf("ImagesStatus = %v, %v, want Missing", got, err)
	}
}

func TestImagesStatus_ラベルが違うものがあればStale(t *testing.T) {
	f := builtImages(t)
	f.replies[labelReply(RelayImage)] = "old\n"
	e := Ensurer{RT: runtime.Podman{}, Eng: f, Defs: threeDefs}
	got, err := e.ImagesStatus(ProfileLayers{})
	if err != nil || got != ImagesStale {
		t.Errorf("ImagesStatus = %v, %v, want Stale", got, err)
	}
}

func TestImagesStatus_プロファイルで重ねるイメージが無ければStale(t *testing.T) {
	f := builtImages(t)
	l := ProfileLayers{Packages: []string{"jq"}}
	e := Ensurer{RT: runtime.Podman{}, Eng: f, Defs: threeDefs}
	got, err := e.ImagesStatus(l)
	if err != nil || got != ImagesStale {
		t.Errorf("ImagesStatus = %v, %v, want Stale", got, err)
	}
	// 重ねたイメージが今のハッシュで作られていれば Ready
	base, _ := DefinitionHash(threeDefs, "agent")
	h := l.Hash(base)
	f.replies[labelReply(AgentImage+":"+h)] = h
	if got, err := e.ImagesStatus(l); err != nil || got != ImagesReady {
		t.Errorf("ImagesStatus = %v, %v, want Ready", got, err)
	}
	if f.called("build") || f.called("run") || f.called("rm") || f.called("image rm") {
		t.Errorf("ビルドや削除をした: %v", f.calls)
	}
}
