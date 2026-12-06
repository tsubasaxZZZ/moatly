package launch

// テストリスト（中継を前と後ろに分け、unix ソケットでつなぐ。ランタイムは偽物）
//   [x] 後ろの中継は moatly-llmup-<中継のハッシュ>。LLM_ROLE=back と宛先・model を渡し、ソケットのボリューム moatly-llmsock-<hash> を書き込み可で /run/moatly-llm にマウントする。内側のネットワークにはつながない
//   [x] 前の中継は moatly-llm-<hash>。LLM_ROLE=front だけを渡し（宛先・model・キーを渡さない）、同じボリュームを読み取り専用でマウントする
//   → 前の中継は、作るときは自分の組み合わせの内側のネットワークだけにつなぐ（set_test.go）
//   [x] 前の中継のハッシュは、最初につないだ内側のネットワークによらない（ほかの組み合わせで起動しても作り直さない）
//   → 後ろの中継を前より先に作る（prepareSet の順で最初から満たす。テストは書かない）
//   [x] API キーのフォルダは後ろの中継にだけマウントする。キーを置き直しても、前も後ろも作り直さない（フォルダのマウントなので新しいキーが見える）
//   [x] 後ろの中継のネットワーク: このマシンの LLM で、ローカルの rootless の Podman なら、そのコンテナだけの pasta（HostLoopback）。それ以外（rootful・リモート・Docker・外の LLM）は moatly-egress

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRun_後ろの中継はソケットのボリュームを書き込み可でマウントし宛先を持ち内側にはつながない(t *testing.T) {
	h := newTestHost(t)
	h.mustRun(Options{})
	hash := testRelay.Hash()
	back := h.serviceRun(RelayBackContainer(hash))
	for _, want := range []string{"LLM_ROLE=back", "LLM_MODE=ollama", "LLM_UPSTREAM=http://host.containers.internal:11434", "LLM_MODEL=qwen3-coder:30b"} {
		if !hasArgPair(back, "-e", want) {
			t.Errorf("back = %q, want -e %s", back, want)
		}
	}
	if want := "type=volume,src=" + RelaySocketVolume(hash) + ",dst=/run/moatly-llm"; !hasArgPair(back, "--mount", want) {
		t.Errorf("back = %q, want --mount %s", back, want)
	}
	if slices.ContainsFunc(back, func(a string) bool { return a == "--network" }) && hasArgPair(back, "--network", InternalNetwork(testSet())) {
		t.Errorf("back = %q, want 内側のネットワークにつながない", back)
	}
	if h.fake.called("network connect --alias " + RelayName + " " + InternalNetwork(testSet()) + " " + RelayBackContainer(hash)) {
		t.Errorf("calls = %q, want 後ろの中継を内側につながない", h.fake.calls)
	}
}

func TestRun_前の中継は役割だけを受け取りソケットのボリュームを読み取り専用でマウントする(t *testing.T) {
	h := newTestHost(t)
	h.mustRun(Options{})
	hash := testRelay.Hash()
	front := h.serviceRun(RelayContainer(hash))
	if !hasArgPair(front, "-e", "LLM_ROLE=front") {
		t.Errorf("front = %q, want -e LLM_ROLE=front", front)
	}
	for _, a := range front {
		if strings.HasPrefix(a, "LLM_") && a != "LLM_ROLE=front" {
			t.Errorf("front = %q, want 宛先・model を渡さない（%s）", front, a)
		}
	}
	if want := "type=volume,src=" + RelaySocketVolume(hash) + ",dst=/run/moatly-llm,readonly"; !hasArgPair(front, "--mount", want) {
		t.Errorf("front = %q, want --mount %s", front, want)
	}
}

// labelOf は、run の引数の --label key=<値> の値。
func labelOf(args []string, key string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--label" && strings.HasPrefix(args[i+1], key+"=") {
			return strings.TrimPrefix(args[i+1], key+"=")
		}
	}
	return ""
}

func TestRun_前の中継はほかの組み合わせで起動しても作り直さない(t *testing.T) {
	relay := RelayContainer(testRelay.Hash())
	h := newTestHost(t)
	h.mustRun(Options{})
	hash := labelOf(h.serviceRun(relay), HashLabel)

	// 同じ中継を使う、宛先の違う組み合わせ。前の中継は同じハッシュで動いている
	h = newTestHost(t)
	h.writeProfile("docs", "egress: [docs.redhat.com:443]\n")
	h.fake.replies[`container inspect --format {{.State.Running}} {{index .Config.Labels "moatly.hash"}} `+relay] = "true " + hash
	h.mustRun(Options{Profiles: []string{"docs"}})
	if h.fake.called("rm -f " + relay) {
		t.Errorf("calls = %q, want 前の中継を作り直さない（connect でつなぐ）", h.fake.calls)
	}
	if net := InternalNetwork(testSet("docs.redhat.com:443")); !h.fake.called("network connect --alias " + RelayName + " " + net + " " + relay) {
		t.Errorf("calls = %q, want %s に connect でつなぐ", h.fake.calls, net)
	}
}

func TestRun_キーを置き直しても前と後ろの中継のハッシュは変わらない(t *testing.T) {
	h := newTestHost(t)
	key := filepath.Join(h.home, ".local", "share", "moatly", "llm", "key")
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(v string) {
		if err := os.WriteFile(key, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	labels := func() (back, front string) {
		h.fake = newFake()
		h.fake.replies["network inspect"] = "true 10.89.0.0/24"
		h.execArgs = nil
		h.mustRun(Options{})
		return labelOf(h.serviceRun(RelayBackContainer(testRelay.Hash())), HashLabel), labelOf(h.serviceRun(RelayContainer(testRelay.Hash())), HashLabel)
	}
	write("sk-old")
	back1, front1 := labels()
	write("sk-new-longer")
	back2, front2 := labels()
	if back1 != back2 {
		t.Errorf("後ろの中継のハッシュが変わった: %s → %s", back1, back2)
	}
	if front1 != front2 {
		t.Errorf("前の中継のハッシュが変わった: %s → %s", front1, front2)
	}
}

func TestRun_このマシンのLLMでローカルのrootlessのPodmanなら後ろの中継はそのコンテナだけのpastaで動く(t *testing.T) {
	h := newTestHost(t)
	h.fake.replies[podmanInfoUserNS] = "true false\n"
	h.mustRun(Options{})
	back := h.serviceRun(RelayBackContainer(testRelay.Hash()))
	if !hasArgPair(back, "--network", "pasta:--map-host-loopback,169.254.1.2") || hasArgPair(back, "--network", NetworkEgress) {
		t.Errorf("back = %q, want --network pasta:--map-host-loopback,169.254.1.2 だけ", back)
	}
}

func TestRun_rootfulやリモートのPodmanなら後ろの中継はegressで動く(t *testing.T) {
	for _, info := range []string{"false true\n", "true true\n", "false false\n"} {
		h := newTestHost(t)
		h.fake.replies[podmanInfoUserNS] = info
		h.mustRun(Options{})
		back := h.serviceRun(RelayBackContainer(testRelay.Hash()))
		if !hasArgPair(back, "--network", NetworkEgress) || slices.ContainsFunc(back, func(a string) bool { return strings.HasPrefix(a, "pasta") }) {
			t.Errorf("info %q: back = %q, want --network moatly-egress", info, back)
		}
	}
}

func TestRelayBackRequest_外のLLMならrootlessでもegressで動く(t *testing.T) {
	remote := Relay{Mode: "openai", Upstream: "https://llm.example", HostHeader: "llm.example", Model: "m"}
	if req := relayBackRequest(remote, true); req.HostLoopback || !slices.Equal(req.Networks, []string{NetworkEgress}) {
		t.Errorf("req = %+v, want moatly-egress", req)
	}
}
