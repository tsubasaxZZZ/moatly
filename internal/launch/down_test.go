package launch

// テストリスト（moatly down の公開の部品）
//   [x] エージェントの名前 down は予約された名前として拒む（自作の定義があっても）
//   [x] RunDown は、ロックの中で、リースを見て、使われていないものだけを消し、結果を書く
//   [x] RunDown --dry-run は何も消さず、一覧だけを書く
//   [x] RunDown --images は、down のあとに使われていない moatly のイメージも消し、最後の 2 行を変える

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAgent_downは予約された名前として拒む(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "down.yaml"), []byte("name: down\ncommand: [sh]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadAgent(dir, "down")
	if err == nil || !strings.Contains(err.Error(), "reserved name") {
		t.Errorf("LoadAgent(down) error = %v, want reserved name", err)
	}
}

func TestRunDown_リースを見て使われていないものだけを消し結果を書く(t *testing.T) {
	h := newTestHost(t)
	state := filepath.Join(h.home, ".local", "share", "moatly")
	l, err := TakeLease(state, setA)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	h.fake.replies["ps -a --format {{.Names}}"] = ProxyContainer(setA) + "\n" + ProxyContainer(setB) + "\n"
	h.fake.replies["container inspect --format "+inventoryFormat+" "+ProxyContainer(setA)] = "|" + InternalNetwork(setA)
	h.fake.replies["container inspect --format "+inventoryFormat+" "+ProxyContainer(setB)] = "redhat|" + InternalNetwork(setB)
	var out strings.Builder
	if err := RunDown(DownOptions{}, h.host(), &out); err != nil {
		t.Fatal(err)
	}
	want := "Removed:\n  container  " + ProxyContainer(setB) + "   (profiles: redhat)\n  network    " + InternalNetwork(setB) + "\n" +
		"Kept (in use by a running agent):\n  container  " + ProxyContainer(setA) + "   (no profile)\n  network    " + InternalNetwork(setA) + "\n" +
		"Images, conversation history and settings are not touched.\n"
	if out.String() != want {
		t.Errorf("出力 =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestRunDown_dry_runは何も消さない(t *testing.T) {
	h := newTestHost(t)
	h.fake.replies["ps -a --format {{.Names}}"] = ProxyContainer(setB) + "\n"
	h.fake.replies["container inspect --format "+inventoryFormat+" "+ProxyContainer(setB)] = "|" + InternalNetwork(setB)
	var out strings.Builder
	if err := RunDown(DownOptions{DryRun: true}, h.host(), &out); err != nil {
		t.Fatal(err)
	}
	if h.fake.called("rm") || h.fake.called("network rm") || !strings.HasPrefix(out.String(), "Would remove") {
		t.Errorf("calls = %q, 出力 = %q", h.fake.calls, out.String())
	}
}

func TestRunDown_imagesはdownのあとにイメージも消す(t *testing.T) {
	h := newTestHost(t)
	h.fake.replies["ps -a --format {{.Names}}"] = ProxyContainer(setB) + "\n"
	h.fake.replies["container inspect --format "+inventoryFormat+" "+ProxyContainer(setB)] = "|" + InternalNetwork(setB)
	h.fake.replies["image ls --filter label=moatly.hash"] = "1067ce066292 " + ProxyImage + ":latest\n"
	var out strings.Builder
	if err := RunDown(DownOptions{Images: true}, h.host(), &out); err != nil {
		t.Fatal(err)
	}
	if !h.fake.calledAfter("rm -f "+ProxyContainer(setB), "image rm "+ProxyImage+":latest") {
		t.Errorf("calls = %q, want proxy を消したあとにイメージを消す", h.fake.calls)
	}
	if !strings.Contains(out.String(), "  image      "+ProxyImage+":latest\n") || !strings.HasSuffix(out.String(), "Conversation history and settings are not touched.\n") {
		t.Errorf("出力 = %q", out.String())
	}
}
