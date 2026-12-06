package launch

// テストリスト（Run: 宛先の組み合わせごとの内側のネットワークと proxy）
//   [x] エージェントは自分の組み合わせの moatly-internal-<hash> にだけつながる
//   [x] proxy は moatly-proxy-<hash>。egress と moatly-internal-<hash> につなぎ、internal の上で別名 moatly-proxy
//   [x] proxy の ALLOW_SUBNET は、その組み合わせのネットワークのサブネット
//   [x] proxy にプロファイルの名前と宛先をラベルで持たせる（表示だけ）
//   [x] 前の中継は上流ごとに moatly-llm-<中継のハッシュ>。自分の内側のネットワークだけに別名 moatly-llm でつないで作り（egress につながない）、ほかの組み合わせの内側には network connect --alias moatly-llm でつなぐ
//   [x] LLM の設定（model など）が違えば、中継も内側のネットワークも proxy も別になる
//   [x] 中継を作り直したら、前につながっていた内側のネットワークにだけつなぎ直す（ほかの中継の組み合わせにはつながない）
//   [x] 前の版の moatly-internal・moatly-proxy は使わない（名前が変わるので、新しい起動は作りも見もしない）

import (
	"testing"
)

func TestRun_エージェントは自分の組み合わせのネットワークにだけつながる(t *testing.T) {
	h := newTestHost(t)
	h.writeProfile("docs", "egress: [docs.redhat.com:443]\n")
	args := h.mustRun(Options{Profiles: []string{"docs"}})
	want := InternalNetwork(testSet("docs.redhat.com:443"))
	n := 0
	for i := range args {
		if args[i] == "--network" {
			n++
		}
	}
	if !hasArgPair(args, "--network", want) || n != 1 {
		t.Errorf("exec = %q, want --network %s だけ", args, want)
	}
}

func TestRun_proxyは組み合わせごとでinternalの上だけで別名moatly_proxy(t *testing.T) {
	h := newTestHost(t)
	h.mustRun(Options{})
	set := testSet()
	p := h.serviceRun(ProxyContainer(set))
	if !hasArgPair(p, "--network", InternalNetwork(set)+":alias="+ProxyName) || !hasArgPair(p, "--network", NetworkEgress) {
		t.Errorf("proxy = %q, want egress と internal（別名 moatly-proxy）", p)
	}
}

func TestRun_proxyにプロファイルの名前と宛先をラベルで持たせる(t *testing.T) {
	h := newTestHost(t)
	h.writeProfile("docs", "egress: [docs.redhat.com:443]\n")
	h.writeProfile("ex", "egress: [example.com:443]\n")
	h.mustRun(Options{Profiles: []string{"docs", "ex"}})
	p := h.serviceRun(ProxyContainer(testSet("docs.redhat.com:443", "example.com:443")))
	if !hasArgPair(p, "--label", ProfilesLabel+"=docs,ex") || !hasArgPair(p, "--label", EgressLabel+"=docs.redhat.com:443,example.com:443") {
		t.Errorf("proxy = %q, want プロファイルと宛先のラベル", p)
	}
}

// relayNetworksInspect は、中継 name のつながるネットワークを読む呼び出し。
func relayNetworksInspect(name string) string {
	return "container inspect --format {{range $k, $v := .NetworkSettings.Networks}}{{$k}} {{end}} " + name
}

func TestRun_前の中継は上流ごとの名前で自分の内側にだけ別名moatly_llmでつないで作りegressにつながない(t *testing.T) {
	h := newTestHost(t)
	relay := RelayContainer(testRelay.Hash())
	net := InternalNetwork(testSet())
	h.mustRun(Options{})
	llm := h.serviceRun(relay)
	if !hasArgPair(llm, "--network", net+":alias="+RelayName) || hasArgPair(llm, "--network", NetworkEgress) {
		t.Errorf("llm = %q, want 作るときは自分の内側（別名 moatly-llm）だけ。egress につながない", llm)
	}

	// もうある前の中継（ほかの組み合わせで作ったもの）は、まだつながっていなければ connect でつなぐ
	h = newTestHost(t)
	h.fake.replies[relayNetworksInspect(relay)] = InternalNetwork(setB) + " \n"
	h.mustRun(Options{})
	if !h.fake.called("network connect --alias " + RelayName + " " + net + " " + relay) {
		t.Errorf("calls = %q, want network connect --alias moatly-llm %s %s", h.fake.calls, net, relay)
	}

	h = newTestHost(t)
	h.fake.replies[relayNetworksInspect(relay)] = net + " \n"
	h.mustRun(Options{})
	if h.fake.called("network connect") {
		t.Errorf("calls = %q, want つながっていれば connect しない", h.fake.calls)
	}
}

func TestRun_LLMの設定が違えば中継も内側のネットワークもproxyも別(t *testing.T) {
	h := newTestHost(t)
	h.env["MOATLY_LLM_MODEL"] = "other-model:7b"
	other := testRelay
	other.Model = "other-model:7b"
	h.mustRun(Options{})
	set := SetHash(nil, other.Hash())
	if set == testSet() {
		t.Fatal("（対照）model が違うのに同じ組み合わせ")
	}
	if h.serviceRun(RelayContainer(other.Hash())) == nil || h.serviceRun(ProxyContainer(set)) == nil {
		t.Errorf("calls = %q, want %s と %s", h.fake.calls, RelayContainer(other.Hash()), ProxyContainer(set))
	}
	if !hasArgPair(h.execArgs, "--network", InternalNetwork(set)) {
		t.Errorf("exec = %q, want --network %s", h.execArgs, InternalNetwork(set))
	}
	if !hasArgPair(h.serviceRun(RelayBackContainer(other.Hash())), "-e", "LLM_MODEL=other-model:7b") {
		t.Errorf("中継に設定の model が渡らない")
	}
}

func TestRun_中継を作り直したら前につながっていた内側のネットワークにだけつなぎ直す(t *testing.T) {
	h := newTestHost(t)
	relay := RelayContainer(testRelay.Hash())
	mine := InternalNetwork(testSet())
	same := InternalNetwork(testSet("docs.redhat.com:443")) // 同じ中継を使う、ほかの組み合わせ
	others := InternalNetwork(setB)                         // ほかの中継を使う組み合わせ
	h.fake.replies["ps -a --format {{.Names}}"] = "moatly-agent-a\nmoatly-agent-b\n"
	h.fake.replies["container inspect --format "+inventoryFormat+" moatly-agent-a"] = "|" + same
	h.fake.replies["container inspect --format "+inventoryFormat+" moatly-agent-b"] = "|" + others
	h.fake.replies["network ls --format {{.Name}}"] = same + "\n" + others + "\n"
	h.fake.replies["container inspect --format {{.State.Running}}"] = "true stale" // ハッシュが違う → 作り直す
	// 作り直す前は same につながっていて、作り直したあとは egress だけ
	h.fake.queue[relayNetworksInspect(relay)] = []string{NetworkEgress + " " + same + "\n"}
	h.fake.replies[relayNetworksInspect(relay)] = NetworkEgress + "\n"
	h.mustRun(Options{})
	if h.serviceRun(relay) == nil {
		t.Fatalf("calls = %q, want 中継を作り直す", h.fake.calls)
	}
	for _, n := range []string{same, mine} {
		if !h.fake.called("network connect --alias " + RelayName + " " + n + " " + relay) {
			t.Errorf("calls = %q, want %s につなぐ", h.fake.calls, n)
		}
	}
	if h.fake.called("network connect --alias " + RelayName + " " + others) {
		t.Errorf("calls = %q, want ほかの中継の組み合わせ %s にはつながない", h.fake.calls, others)
	}
}

// testRelay は、newTestHost の初期の設定（このマシンの Ollama、Podman）の中継。
var testRelay = Relay{Mode: "ollama", Upstream: "http://host.containers.internal:11434", HostHeader: "localhost:11434", Prefix: "/v1", Model: "qwen3-coder:30b", HostAccess: true}

// testSet は、newTestHost の初期の中継で、宛先 egress の組み合わせのハッシュ。
func testSet(egress ...string) string { return SetHash(egress, testRelay.Hash()) }
