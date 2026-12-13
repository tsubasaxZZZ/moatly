package launch

// テストリスト（MCP と OpenTelemetry の中継をまとめた service。前 moatly-svc-<hash>・後ろ moatly-svcup-<hash>・ソケット moatly-svcsock-<hash>）
//   [x] 中継のハッシュは「種類の行と URL の行」の SHA-256 の先頭 12 桁。種類が違えば同じ URL でも違う
//   [x] コンテナとボリュームの名前はハッシュで決まる（moatly-svc-・moatly-svcup-・moatly-svcsock-）
//   [x] 組み合わせのハッシュは、中継が無ければ宛先の行と relay= の行だけ。あれば並べた svc=<hash> の行を足し、順によらない
//   [x] Down: 使われていない前と後ろの中継とソケットのボリュームを消す。使われていれば残す。後ろの中継を消してからボリュームを消す
//   [x] Down: v0.4.0 以前の名前（moatly-mcp-・moatly-mcpup-・moatly-mcpsock-・moatly-otel-・moatly-otelup-・moatly-otelsock-）も見つけて消す

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"testing"
)

func TestServiceHash_種類の行とURLの行のSHA256で種類が違えば違う(t *testing.T) {
	const url = "http://localhost:3000/x"
	sum := sha256.Sum256([]byte("mcp\n" + url))
	if got := ServiceHash("mcp", url); got != hex.EncodeToString(sum[:])[:12] {
		t.Errorf("ServiceHash = %q", got)
	}
	if ServiceHash("mcp", url) == ServiceHash("otel", url) {
		t.Error("種類が違っても同じハッシュ")
	}
	if ServiceHash("mcp", url) == ServiceHash("mcp", url+"/") {
		t.Error("URL が違っても同じハッシュ")
	}
}

func TestServiceの名前はハッシュで決まる(t *testing.T) {
	const h = "0123456789ab"
	if ServiceContainer(h) != "moatly-svc-"+h || ServiceBackContainer(h) != "moatly-svcup-"+h || ServiceSocketVolume(h) != "moatly-svcsock-"+h {
		t.Errorf("names: %s %s %s", ServiceContainer(h), ServiceBackContainer(h), ServiceSocketVolume(h))
	}
}

func TestServiceRelay_ハッシュと前の中継の名前は種類とURLで決まる(t *testing.T) {
	m := MCPRelayFor(mcpEndpoint(t, "docs", testMCPURL), "h")
	if m.Hash() != ServiceHash("mcp", testMCPURL) {
		t.Errorf("mcp: Hash() = %q", m.Hash())
	}
	o := OTelRelayFor(otelEndpoint(t, testOTelURL), "h")
	if o.Hash() != ServiceHash("otel", testOTelURL) {
		t.Errorf("otel: Hash() = %q", o.Hash())
	}
}

func TestSetHash_中継が無ければ前と同じであれば並べたsvcの行を足し順によらない(t *testing.T) {
	sha := func(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:])[:12] }
	if got, want := SetHash([]string{"a.example:443"}, "r"), sha("a.example:443\nrelay=r"); got != want {
		t.Errorf("中継なし: %s, want %s", got, want)
	}
	// 式: 宛先の行・relay= の行のあとに、並べた svc=<hash> の行（tests/integration も同じ式）
	want := sha("a.example:443\nrelay=r\nsvc=aaa\nsvc=bbb")
	if got := SetHash([]string{"a.example:443"}, "r", "bbb", "aaa"); got != want {
		t.Errorf("SetHash = %s, want %s", got, want)
	}
	if got := SetHash([]string{"a.example:443"}, "r", "aaa", "bbb", "aaa"); got != want {
		t.Errorf("重なり: %s, want %s", got, want)
	}
}

func TestDown_使われていないserviceの前と後ろの中継とソケットを消し使われていれば残す(t *testing.T) {
	const used, unused = "aaaaaaaaaaaa", "bbbbbbbbbbbb"
	w := newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).
		container(ServiceContainer(used), "", InternalNetwork(setA)).
		container(ServiceBackContainer(used), "", NetworkEgress).
		container(ServiceContainer(unused), "", InternalNetwork(setB)).
		container(ServiceBackContainer(unused), "", NetworkEgress).
		networks(NetworkEgress, InternalNetwork(setA), InternalNetwork(setB)).
		volumes(ServiceSocketVolume(used), ServiceSocketVolume(unused))
	r, err := w.down("", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"container " + ServiceContainer(unused), "container " + ServiceBackContainer(unused), "volume " + ServiceSocketVolume(unused)} {
		if !slices.Contains(names(r.Removed), want) {
			t.Errorf("Removed = %q, want %s", names(r.Removed), want)
		}
	}
	for _, want := range []string{"container " + ServiceContainer(used), "container " + ServiceBackContainer(used), "volume " + ServiceSocketVolume(used)} {
		if !slices.Contains(names(r.Kept), want) {
			t.Errorf("Kept = %q, want %s", names(r.Kept), want)
		}
	}
	// 後ろの中継を消してから、ソケットのボリュームを消す
	if !w.f.calledAfter("rm -f "+ServiceBackContainer(unused), "volume rm "+ServiceSocketVolume(unused)) {
		t.Errorf("calls = %q", w.f.calls)
	}
}

func TestDown_v040以前のMCPとOTelの中継の名前も見つけて消し使われていれば残す(t *testing.T) {
	const used, unused = "aaaaaaaaaaaa", "bbbbbbbbbbbb"
	w := newWorld().
		container("moatly-agent-1", "", InternalNetwork(setA)).
		container("moatly-mcp-"+used, "", InternalNetwork(setA)).
		container("moatly-mcpup-"+used, "", NetworkEgress).
		container("moatly-mcp-"+unused, "", InternalNetwork(setB)).
		container("moatly-mcpup-"+unused, "", NetworkEgress).
		container("moatly-otel-"+used, "", InternalNetwork(setA)).
		container("moatly-otelup-"+used, "", NetworkEgress).
		container("moatly-otel-"+unused, "", InternalNetwork(setB)).
		container("moatly-otelup-"+unused, "", NetworkEgress).
		networks(NetworkEgress, InternalNetwork(setA), InternalNetwork(setB)).
		volumes("moatly-mcpsock-"+used, "moatly-mcpsock-"+unused, "moatly-otelsock-"+used, "moatly-otelsock-"+unused)
	r, err := w.down("", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"mcp", "otel"} {
		for _, want := range []string{"container moatly-" + k + "-" + unused, "container moatly-" + k + "up-" + unused, "volume moatly-" + k + "sock-" + unused} {
			if !slices.Contains(names(r.Removed), want) {
				t.Errorf("Removed = %q, want %s", names(r.Removed), want)
			}
		}
		for _, want := range []string{"container moatly-" + k + "-" + used, "container moatly-" + k + "up-" + used, "volume moatly-" + k + "sock-" + used} {
			if !slices.Contains(names(r.Kept), want) {
				t.Errorf("Kept = %q, want %s", names(r.Kept), want)
			}
		}
		if !w.f.calledAfter("rm -f moatly-"+k+"up-"+unused, "volume rm moatly-"+k+"sock-"+unused) {
			t.Errorf("calls = %q", w.f.calls)
		}
	}
}
