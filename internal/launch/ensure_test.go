package launch

// テストリスト（ネットワーク・イメージ・出口のコンテナを用意する。ランタイムは偽物）
//   [x] ネットワークがなければ作る（組み合わせの moatly-internal-<hash> は --internal 付き、egress は付けない）
//   [x] 同時に起動して作ろうとし「もうある」で作れなくても、あればそれを使う
//   [x] ネットワークがあれば作らない。internal のサブネットを返す
//   [x] 既にある moatly-internal-<hash> が internal でなければ止める（柵が成り立たない）
//   [x] イメージのラベルのハッシュが定義と同じなら作らない
//   [x] 違う・イメージがないなら、定義を書き出して、ハッシュのラベルを付けて作る
//   [x] 作るときは、時間がかかることを先に 1 行出す
//   [-] 作らないときは何も出さない（出すのは作るときだけなので最初から通る。テストは書かない）
//   [x] 出口のコンテナが同じハッシュで動いていれば作り直さない
//   [x] ハッシュが違う・止まっている・ないなら、消してから作る
//   [x] 同時に起動して作れなくても、同じハッシュで動いていればそれを使う
//   [x] 作り直したかどうかを返す（moatly-llm を作り直したら、使われている内側のネットワークにつなぎ直す）
//   [x] コンテナのハッシュは、引数とイメージのハッシュから決まる

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tsubasaxZZZ/moatly/internal/runtime"
	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

func TestEnsureNetworks_なければ作る(t *testing.T) {
	f := newFake()
	f.failN["network inspect --format {{.Internal}} {{range .Subnets}}{{.Subnet}} {{end}} "+testNet] = 1
	f.failN["network inspect --format {{.Internal}} {{range .Subnets}}{{.Subnet}} {{end}} moatly-egress"] = 1
	f.replies["network inspect"] = "true 10.89.0.0/24"
	e := Ensurer{RT: runtime.Podman{}, Eng: f}
	if _, err := e.Networks(testNet); err != nil {
		t.Fatalf("Networks() error = %v", err)
	}
	if !f.called("network create --internal "+testNet) || !f.called("network create moatly-egress") {
		t.Errorf("calls = %q, want 両方のネットワークを作る", f.calls)
	}
}

func TestEnsureNetworks_あれば作らずinternalのサブネットを返す(t *testing.T) {
	f := newFake()
	f.replies["network inspect --format {{.Internal}} {{range .Subnets}}{{.Subnet}} {{end}} "+testNet] = "true 10.89.0.0/24 \n"
	f.replies["network inspect --format {{.Internal}} {{range .Subnets}}{{.Subnet}} {{end}} moatly-egress"] = "false 10.89.1.0/24 \n"
	e := Ensurer{RT: runtime.Podman{}, Eng: f}
	subnet, err := e.Networks(testNet)
	if err != nil || subnet != "10.89.0.0/24" {
		t.Errorf("Networks() = %q, %v, want 10.89.0.0/24", subnet, err)
	}
	if f.called("network create") {
		t.Errorf("calls = %q, want 作らない", f.calls)
	}
}

func TestEnsureNetworks_既にあるinternalがinternalでなければ止める(t *testing.T) {
	f := newFake()
	f.replies["network inspect"] = "false 10.89.0.0/24 \n"
	e := Ensurer{RT: runtime.Podman{}, Eng: f}
	if _, err := e.Networks(testNet); err == nil || !strings.Contains(err.Error(), "network rm "+testNet) {
		t.Errorf("Networks() error = %v, want 消し方の案内付きのエラー", err)
	}
}

var defs = fstest.MapFS{"proxy/Containerfile": {Data: []byte("FROM alpine")}}

func TestEnsureImage_ラベルのハッシュが同じなら作らない(t *testing.T) {
	h, _ := DefinitionHash(defs, "proxy")
	f := newFake()
	f.replies["image inspect"] = h + "\n"
	e := Ensurer{RT: runtime.Podman{}, Eng: f, Defs: defs}
	got, err := e.Image(ProxyImage, "proxy")
	if err != nil || got != h {
		t.Errorf("Image() = %q, %v, want %q", got, err, h)
	}
	if f.called("build") {
		t.Errorf("calls = %q, want 作らない", f.calls)
	}
}

func TestEnsureImage_違うかなければハッシュのラベルを付けて作る(t *testing.T) {
	h, _ := DefinitionHash(defs, "proxy")
	for _, reply := range []string{"old\n", ""} {
		f := newFake()
		f.replies["image inspect"] = reply
		if reply == "" {
			f.fails["image inspect"] = true
		}
		e := Ensurer{RT: runtime.Podman{}, Eng: f, Defs: defs}
		if _, err := e.Image(ProxyImage, "proxy"); err != nil {
			t.Fatalf("Image() error = %v", err)
		}
		if !f.called("build -t localhost/moatly-proxy --label moatly.hash=" + h + " -f ") {
			t.Errorf("calls = %q, want ラベル付きの build", f.calls)
		}
	}
}

func TestEnsureImage_作るときは時間がかかることを先に1行出す(t *testing.T) {
	f := newFake()
	f.fails["image inspect"] = true
	var out strings.Builder
	e := Ensurer{RT: runtime.Podman{}, Eng: f, Defs: defs, Stderr: &out}
	if _, err := e.Image(ProxyImage, "proxy"); err != nil {
		t.Fatalf("Image() error = %v", err)
	}
	want := "Building image localhost/moatly-proxy (first run or after an update; this can take a few minutes)…\n"
	if out.String() != want {
		t.Errorf("出力 = %q, want %q", out.String(), want)
	}
}

func proxyService() runtime.ServiceRequest {
	return runtime.ServiceRequest{
		Name: ProxyName, Image: ProxyImage,
		Networks: []string{NetworkEgress, sandbox.NetworkInternal},
		Env:      map[string]string{"ALLOW_SUBNET": "10.89.0.0/24", "MOATLY_EGRESS": ""},
	}
}

func TestServiceHash_引数とイメージのハッシュから決まる(t *testing.T) {
	e := Ensurer{RT: runtime.Podman{}}
	a, _ := e.ServiceHash(proxyService(), "img1")
	b, _ := e.ServiceHash(proxyService(), "img1")
	c, _ := e.ServiceHash(proxyService(), "img2")
	changed := proxyService()
	changed.Env["MOATLY_EGRESS"] = "docs.redhat.com:443"
	d, _ := e.ServiceHash(changed, "img1")
	if a == "" || a != b || a == c || a == d {
		t.Errorf("hashes = %q %q %q %q", a, b, c, d)
	}
}

func TestEnsureService_同じハッシュで動いていれば作り直さない(t *testing.T) {
	e := Ensurer{RT: runtime.Podman{}}
	h, _ := e.ServiceHash(proxyService(), "img1")
	f := newFake()
	f.replies["container inspect"] = "true " + h + "\n"
	e.Eng = f
	if _, err := e.Service(proxyService(), "img1"); err != nil {
		t.Fatal(err)
	}
	if f.called("rm") || f.called("run") {
		t.Errorf("calls = %q, want 作り直さない", f.calls)
	}
}

func TestEnsureService_ハッシュが違う止まっているないなら消してから作る(t *testing.T) {
	e := Ensurer{RT: runtime.Podman{}}
	h, _ := e.ServiceHash(proxyService(), "img1")
	for _, reply := range []string{"true old", "false " + h, ""} {
		f := newFake()
		f.replies["container inspect"] = reply
		if reply == "" {
			f.fails["container inspect"] = true
		}
		e.Eng = f
		if _, err := e.Service(proxyService(), "img1"); err != nil {
			t.Fatal(err)
		}
		rm, run := -1, -1
		for i, c := range f.calls {
			line := strings.Join(c, " ")
			if line == "rm -f moatly-proxy" {
				rm = i
			}
			if strings.HasPrefix(line, "run -d") && strings.Contains(line, "--label moatly.hash="+h) {
				run = i
			}
		}
		if rm < 0 || run < rm {
			t.Errorf("reply %q: calls = %q, want rm -f のあとに、ハッシュのラベル付きで run", reply, f.calls)
		}
	}
}

const testNet = "moatly-internal-0123456789ab"

func TestEnsureNetworks_同時に作ろうとしてもうあると言われてもあれば使う(t *testing.T) {
	f := newFake()
	f.failN["network inspect --format {{.Internal}} {{range .Subnets}}{{.Subnet}} {{end}} "+testNet] = 1
	f.fails["network create --internal "+testNet] = true
	f.replies["network inspect"] = "true 10.89.3.0/24"
	e := Ensurer{RT: runtime.Podman{}, Eng: f}
	if subnet, err := e.Networks(testNet); err != nil || subnet != "10.89.3.0/24" {
		t.Errorf("Networks() = %q, %v, want 10.89.3.0/24", subnet, err)
	}
}

func TestEnsureService_同時に作れなくても同じハッシュで動いていれば使う(t *testing.T) {
	e := Ensurer{RT: runtime.Podman{}}
	h, _ := e.ServiceHash(proxyService(), "img1")
	f := newFake()
	f.failN["container inspect"] = 1
	f.replies["container inspect"] = "true " + h
	f.fails["run -d"] = true
	e.Eng = f
	if _, err := e.Service(proxyService(), "img1"); err != nil {
		t.Errorf("Service() error = %v, want 動いているものを使う", err)
	}
}

func TestEnsureService_作り直したかを返す(t *testing.T) {
	e := Ensurer{RT: runtime.Podman{}}
	h, _ := e.ServiceHash(proxyService(), "img1")
	f := newFake()
	f.replies["container inspect"] = "true " + h
	e.Eng = f
	if again, err := e.Service(proxyService(), "img1"); err != nil || again {
		t.Errorf("Service() = %v, %v, want 作り直さない", again, err)
	}
	f.replies["container inspect"] = "true old"
	if again, err := e.Service(proxyService(), "img1"); err != nil || !again {
		t.Errorf("Service() = %v, %v, want 作り直した", again, err)
	}
}

func TestEnsureConnect_同じネットワークが2回あっても1回だけ別名付きでつなぐ(t *testing.T) {
	f := newFake()
	relay := RelayContainer("0123456789ab")
	f.replies[relayNetworksInspect(relay)] = NetworkEgress + "\n"
	e := Ensurer{RT: runtime.Podman{}, Eng: f}
	if err := e.Connect(relay, RelayName, testNet, testNet); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range f.calls {
		if strings.Join(c, " ") == "network connect --alias "+RelayName+" "+testNet+" "+relay {
			n++
		}
	}
	if n != 1 {
		t.Errorf("connect = %d 回, want 1", n)
	}
}
