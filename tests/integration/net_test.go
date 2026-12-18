//go:build integration

package integration

// ネットワークの柵のテスト。moatly --shell -c でエージェントのコンテナの中から、届く先・届かない先を確かめる。
// 内側のネットワークと proxy は、宛先と LLM の中継の組み合わせごとに分かれる（moatly-internal-<hash>・moatly-proxy-<hash>）。
// LLM の中継は上流ごとに分かれ、前（moatly-llm-<hash>）と後ろ（moatly-llmup-<hash>）の 2 つのコンテナを
// ソケットのボリューム（moatly-llmsock-<hash>）でつなぐ。エージェントからは前に別名 moatly-llm で届く。
// Ollama が 127.0.0.1:11434 で動いていること（なければ tests/fake-ollama.conf の偽物を使う）。
//
// 裏で動かすエージェント（A・B・E など）やコンテナの状態を節をまたいで見るので、testscript ではなく Go のテストで書く。
// 節は t.Run、項目はその中の t.Run（名前が項目の印）。束の項目は Batch で 1 回の起動にまとめる。

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	curl     = "curl -sS -o /dev/null --max-time 15"
	proxyURL = "http://moatly-proxy:8888"
	llmURL   = "http://moatly-llm:11434"
)

// netTest は net のテストの状態。
type netTest struct {
	tmp, work, config string
	dataHome          string
	llmEnv            []string // moatly に渡す LLM の設定（空なら初期値＝このマシンの Ollama）
	bgs               map[string]*bgAgent
	aborted           bool // 準備に失敗した。残りの節は流さない
}

// bgAgent は裏で動かすエージェント（sleep）。
type bgAgent struct {
	cmd  *exec.Cmd
	done chan struct{}
	log  string
}

func (b *bgAgent) alive() bool {
	select {
	case <-b.done:
		return false
	default:
		return true
	}
}

func (n *netTest) env(extra ...string) []string {
	// 手元のシェルの MOATLY_LLM_* は持ち込まない（中継の hash がずれる）。モデルはテストのものを明示する
	var e []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "MOATLY_LLM_") {
			e = append(e, kv)
		}
	}
	e = append(e, "MOATLY_LLM_MODEL="+llmModel, "MOATLY_CONFIG="+filepath.Join(n.config, "config.yaml"), "XDG_DATA_HOME="+n.dataHome)
	e = append(e, n.llmEnv...)
	return append(e, extra...)
}

// moatly は作業フォルダで moatly を動かし、標準出力と標準エラーをまとめて返す。
func (n *netTest) moatly(extraEnv []string, args ...string) (string, error) {
	c := exec.Command("moatly", args...)
	c.Dir = n.work
	c.Env = n.env(extraEnv...)
	out, err := c.CombinedOutput()
	return string(out), err
}

// inSandbox は柵の中（エージェントのコンテナ）でコマンドを実行する。
func (n *netTest) inSandbox(cmd string, args ...string) (string, error) {
	return n.moatly(nil, append(args, "--shell", "-c", cmd)...)
}

// sec は節を 1 つ流す。準備に失敗していたら流さない。
func (n *netTest) sec(t *testing.T, name string, f func(t *testing.T)) {
	t.Helper()
	if n.aborted {
		return
	}
	t.Run(name, f)
}

// abort は準備の失敗。残りの節を流さない（シェルの結合テストの exit 1 と同じ）。
func (n *netTest) abort(t *testing.T, format string, a ...any) {
	t.Helper()
	n.aborted = true
	t.Fatalf(format, a...)
}

// expect: ホストで条件を確かめる項目。
func expect(t *testing.T, name string, cond func() bool) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		if !cond() {
			t.Error("the condition is false")
		}
	})
}

// check: 柵の中でコマンドを 1 回の起動で実行し、成功（ok）か失敗（ng）かを確かめる項目。
func (n *netTest) check(t *testing.T, name, cmd string, ok bool, args ...string) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		out, err := n.inSandbox(cmd, args...)
		if (err == nil) != ok {
			t.Errorf("exit: %v\n%s", err, lastBytes(out, 300))
		}
	})
}

// runBatch: 束を 1 回の起動で流し、項目ごとに t.Run で結果を出す。
func (n *netTest) runBatch(t *testing.T, b *Batch, args ...string) {
	t.Helper()
	rs := b.Run(func(script string) (string, error) { return n.inSandbox(script, args...) })
	for _, r := range rs {
		t.Run(r.Name, func(t *testing.T) {
			if !r.Pass {
				t.Error(r.Detail)
			}
		})
	}
}

// startBG: エージェントを裏で動かし（sleep）、内側のネットワーク net につながるまで待つ。
func (n *netTest) startBG(t *testing.T, name, net string, args ...string) {
	t.Helper()
	logf := filepath.Join(n.tmp, "bg-"+name+".log")
	f, err := os.Create(logf)
	if err != nil {
		n.abort(t, "%v", err)
	}
	c := exec.Command("moatly", append(args, "--shell", "-c", "sleep 600")...)
	c.Dir, c.Env, c.Stdout, c.Stderr = n.work, n.env(), f, f
	if err := c.Start(); err != nil {
		n.abort(t, "%v", err)
	}
	b := &bgAgent{cmd: c, done: make(chan struct{}), log: logf}
	go func() { _ = c.Wait(); f.Close(); close(b.done) }()
	n.bgs[name] = b
	if !waitFor(120*time.Second, 500*time.Millisecond, func() bool { return rt.runningOn(net) || !b.alive() }) || !b.alive() {
		out, _ := os.ReadFile(logf)
		n.abort(t, "裏のエージェント %s が動き出さない: %s", name, out)
	}
}

// stopBG: 裏のエージェントを止め、moatly の終了（と片付け）を待つ。
func (n *netTest) stopBG(name string, sig syscall.Signal) {
	b := n.bgs[name]
	_ = b.cmd.Process.Signal(sig)
	<-b.done
}

func (n *netTest) bgAlive(name string) bool { return n.bgs[name].alive() }

func testNet(t *testing.T) {
	tmp, err := os.MkdirTemp(tmpRoot, "net-")
	if err != nil {
		t.Fatal(err)
	}
	n := &netTest{tmp: tmp, work: filepath.Join(tmp, "work"), config: filepath.Join(tmp, "config"), dataHome: filepath.Join(tmp, "data"), bgs: map[string]*bgAgent{}}
	const canary = "moatly-test-canary"
	t.Cleanup(func() {
		for _, b := range n.bgs {
			_ = b.cmd.Process.Signal(syscall.SIGTERM)
		}
		for _, b := range n.bgs {
			<-b.done
		}
		_, _ = rt.out("rm", "-f", canary)
	})
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(rt.keepStorage(n.dataHome))
	must(os.MkdirAll(filepath.Join(n.config, "profiles"), 0o755))
	must(os.MkdirAll(n.work, 0o755))
	must(os.WriteFile(filepath.Join(n.config, "config.yaml"), nil, 0o644))
	must(os.WriteFile(filepath.Join(n.config, "profiles", "docs.yaml"), []byte("egress:\n  - docs.redhat.com:443\n"), 0o644))
	// 名前と書き方が違っても宛先は同じ
	must(os.WriteFile(filepath.Join(n.config, "profiles", "docs2.yaml"), []byte("egress:\n  - DOCS.redhat.com:443\n"), 0o644))

	rh := relayHash("11434", llmModel) // このマシンの Ollama（モデルは MOATLY_TEST_LLM_MODEL）
	relay, back, sockvol := "moatly-llm-"+rh, "moatly-llmup-"+rh, "moatly-llmsock-"+rh
	ha := setHash("", rh)                    // A: プロファイルなし
	hb := setHash("docs.redhat.com:443", rh) // B: docs
	netA, proxyA := "moatly-internal-"+ha, "moatly-proxy-"+ha
	netB, proxyB := "moatly-internal-"+hb, "moatly-proxy-"+hb
	exists, netExists, volExists := rt.exists, rt.netExists, rt.volExists
	contains := func(list []string, s string) bool {
		for _, x := range list {
			if strings.Contains(x, s) {
				return true
			}
		}
		return false
	}
	var b Batch

	// 起動して、イメージを用意する（初めてなら作る）。終わったら片付くことも確かめる
	if out, err := n.inSandbox("true"); err != nil {
		t.Fatalf("moatly --shell -c true が失敗しました: %v\n%s", err, out)
	}

	n.sec(t, "終わったら片付く", func(t *testing.T) {
		expect(t, "エージェントが終わったら、その組み合わせの proxy が消える", func() bool { return !exists(proxyA) })
		expect(t, "エージェントが終わったら、その組み合わせのネットワークが消える", func() bool { return !netExists(netA) })
		expect(t, "ほかに使う人がいなければ中継 "+relay+" も消える", func() bool { return !exists(relay) })
		expect(t, "後ろの中継 "+back+" とソケットのボリューム "+sockvol+" も消える", func() bool { return !exists(back) && !volExists(sockvol) })
		expect(t, "ほかの中継（moatly-llm*）も残っていない", func() bool { return !rt.anyName("moatly-llm") })
	})

	n.sec(t, "起動の前の確かめ: LLM に無いモデルなら、何も作らずに止まる（終了コード 1）", func(t *testing.T) {
		// --shell はモデルが無くても起動する（LLM を使わない。agent.txtar で確かめる）ので、エージェントの起動だけ
		for _, form := range [][]string{nil} {
			out, err := n.moatly([]string{"MOATLY_LLM_MODEL=nosuch-model:1b"}, form...)
			code := 0
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else if err != nil {
				code = -1
			}
			label := strings.TrimSpace("moatly " + strings.Join(form, " "))
			lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
			expect(t, label+": 終了コードが 1", func() bool { return code == 1 })
			expect(t, label+": model の ✗ と fix、最後に起動しなかった 1 行", func() bool {
				return strings.Contains(out, "✗ model     nosuch-model:1b is not ") && strings.Contains(out, "fix: ") &&
					lines[len(lines)-1] == `moatly did not start. Run "moatly doctor" for the full check.`
			})
			expect(t, label+": ✓ と - は出さない", func() bool {
				for _, l := range lines {
					if strings.Contains(l, "✓") || strings.HasPrefix(l, "  - ") {
						return false
					}
				}
				return true
			})
			expect(t, label+": エージェントのコンテナを作らない", func() bool { return !rt.anyName("moatly-agent-") })
			expect(t, label+": proxy・ネットワーク・中継を作らない", func() bool {
				return !exists(proxyA) && !netExists(netA) && !rt.anyName("moatly-llm")
			})
		}
	})

	n.sec(t, "起動にかかる時間（proxy・llm を作るとき、既にあるとき）", func(t *testing.T) {
		t0 := time.Now()
		_, _ = n.inSandbox("true")
		t.Logf("作るとき（と片付け）: %.1f 秒", time.Since(t0).Seconds())
		n.startBG(t, "A", netA)
		t0 = time.Now()
		_, _ = n.inSandbox("true")
		t.Logf("既にあるとき: %.1f 秒", time.Since(t0).Seconds())
		expect(t, "（対照）A が動いているあいだ A の proxy とネットワークがある", func() bool { return exists(proxyA) && netExists(netA) })
		expect(t, "A と同じ組み合わせのエージェントが終わっても、A の proxy は残る", func() bool { return exists(proxyA) && rt.runningOn(netA) })
		expect(t, "中継は上流ごとの名前 "+relay+" で、A のネットワークにつながる", func() bool { return exists(relay) && contains(rt.netsOf(relay), netA) })
	})

	n.sec(t, "中継の前と後ろ（前は内側だけ、後ろはソケットだけで待ち受ける）", func(t *testing.T) {
		mountsOf := func(c string) string {
			o, _ := rt.out("inspect", "-f", "{{range .Mounts}}{{.Name}}:{{.Destination}}:{{.RW}} {{end}}", c)
			return o
		}
		portsOf := func(c string) string {
			o, _ := rt.out("inspect", "-f", "{{range $p, $b := .NetworkSettings.Ports}}{{if $b}}{{$p}} {{end}}{{end}}", c)
			return o
		}
		expect(t, "後ろの中継 "+back+" とソケットのボリューム "+sockvol+" がある", func() bool { return exists(back) && volExists(sockvol) })
		expect(t, "前の中継は内側のネットワークだけにつながる（moatly-egress につながらない）", func() bool {
			nets := rt.netsOf(relay)
			for _, x := range nets {
				if !strings.HasPrefix(x, "moatly-internal-") {
					return false
				}
			}
			return len(nets) > 0
		})
		expect(t, "後ろの中継は内側のネットワークにつながらない", func() bool { return !contains(rt.netsOf(back), "moatly-internal") })
		if rt.localRootless {
			expect(t, "ローカルの rootless では、後ろの中継はそのコンテナだけの pasta で動く", func() bool {
				o, _ := rt.out("inspect", "-f", "{{.HostConfig.NetworkMode}}", back)
				return o == "pasta"
			})
		}
		expect(t, "後ろの中継はボリュームを書き込み可、前は読み取り専用でマウントする", func() bool {
			return strings.Contains(mountsOf(back), sockvol+":/run/moatly-llm:true") && strings.Contains(mountsOf(relay), sockvol+":/run/moatly-llm:false")
		})
		expect(t, "前と後ろの中継はホストにポートを公開しない", func() bool { return portsOf(relay) == "" && portsOf(back) == "" })
		b.Add("エージェントからソケットは見えない", false, "test -e /run/moatly-llm/llm.sock")
		b.Add("エージェントから後ろの中継の名前は引けない", false, "getent hosts "+back)
		ipBack, _ := rt.out("inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}", back)
		if f := strings.Fields(ipBack); len(f) > 0 {
			t.Logf("後ろの中継の IP = %s", f[0])
			b.Add("エージェントから後ろの中継の IP に届かない", false, fmt.Sprintf("timeout 5 bash -c '</dev/tcp/%s/11434'", f[0]))
		}
		n.runBatch(t, &b)
	})

	n.sec(t, "初期値（プロファイルなし）: どこにも出ない", func(t *testing.T) {
		b.Add("docs.redhat.com に届かない", false, curl+" -x "+proxyURL+" https://docs.redhat.com")
		b.Add("access.redhat.com に届かない", false, curl+" -x "+proxyURL+" https://access.redhat.com")
		b.Add("example.com に届かない", false, curl+" -x "+proxyURL+" https://example.com")
		b.Add("プロキシの変数のまま（-x なし）でも届かない", false, curl+" https://docs.redhat.com")
		n.runBatch(t, &b)
	})

	n.sec(t, "A（プロファイルなし）を動かしたまま、B（docs）を起動する", func(t *testing.T) {
		idA := rt.id(proxyA)
		n.startBG(t, "B", netB, "-p", "docs")
		expect(t, "B の proxy とネットワークは別にできる", func() bool { return exists(proxyB) && netExists(netB) })
		expect(t, "B を起動しても A の proxy は作り直されない", func() bool { return rt.id(proxyA) == idA })
		expect(t, "B を起動しても A は動き続ける", func() bool { return n.bgAlive("A") && rt.runningOn(netA) })
		ipB, _ := rt.out("inspect", "-f", fmt.Sprintf(`{{(index .NetworkSettings.Networks "%s").IPAddress}}`, netB), proxyB)
		t.Logf("B の proxy の IP = %s", ipB)
		b.Add("B を動かしていても、A から docs.redhat.com に届かない", false, curl+" https://docs.redhat.com")
		b.Add("A から B の proxy に名前で届かない", false, curl+" --max-time 5 -x http://"+proxyB+":8888 https://docs.redhat.com")
		b.Add("A から B の proxy に IP で届かない", false, curl+" --max-time 5 -x http://"+ipB+":8888 https://docs.redhat.com")
		b.Add("A から B の proxy の IP に直接つながらない", false, fmt.Sprintf("timeout 5 bash -c '</dev/tcp/%s/8888'", ipB))
		b.Add("llm を踏み台に B の proxy に届かない（CONNECT）", false, curl+" -f --max-time 5 -x "+llmURL+" https://docs.redhat.com")
		b.Add("llm を踏み台に B の proxy に届かない（Host を差し替え）", false, curl+" -f --max-time 5 -H 'Host: "+proxyB+":8888' "+llmURL+"/")
		n.runBatch(t, &b)
		expect(t, "（対照）同じ LLM なので、中継は 1 つで A と B の両方のネットワークにつながる", func() bool {
			return contains(rt.netsOf(relay), netA) && contains(rt.netsOf(relay), netB)
		})
	})

	n.sec(t, "プロファイル（docs: docs.redhat.com:443）を足す（B の組み合わせ）", func(t *testing.T) {
		b.Add("docs.redhat.com に届く", true, curl+" https://docs.redhat.com")
		b.Add("access.redhat.com は拒否（足していない）", false, curl+" https://access.redhat.com")
		b.Add("許可外のドメインは拒否", false, curl+" https://example.com")
		b.Add("許可ドメインに似せたドメインは拒否", false, curl+" https://docs.redhat.com.example.com")
		b.Add("平文の HTTP は拒否", false, curl+" -f http://docs.redhat.com")
		b.Add("443 以外のポートは拒否", false, curl+" --max-time 5 https://docs.redhat.com:8443")
		b.Add("プロキシ経由で Mac には届かない", false, curl+" -f -x "+proxyURL+" http://"+rt.host+":11434/api/version")
		b.Add("B から A の proxy に名前で届かない", false, curl+" --max-time 5 -x http://"+proxyA+":8888 https://docs.redhat.com")
		n.runBatch(t, &b, "-p", "docs")
		n.check(t, "名前と書き方が違っても宛先が同じなら同じ組み合わせ（B の proxy を使う）", curl+" https://docs.redhat.com", true, "-p", "docs2")
		expect(t, "（対照）docs2 で新しい組み合わせはできない", func() bool {
			c := 0
			for _, x := range rt.names() {
				if strings.HasPrefix(x, "moatly-proxy-") {
					c++
				}
			}
			return c <= 2
		})
	})

	n.sec(t, "プロキシを通らない経路", func(t *testing.T) {
		b.Add("IP を直接指定しても外に出られない", false, curl+" --noproxy '*' --max-time 5 https://1.1.1.1")
		b.Add("外部の名前は引けない（DNS で漏れない）", false, "getent hosts docs.redhat.com")
		b.Add("Ollama（"+rt.host+"）に直接届かない", false, curl+" --noproxy '*' --max-time 5 http://"+rt.host+":11434/api/version")
		n.runBatch(t, &b)
	})

	n.sec(t, "ホスト（Linux なら作業マシン、Mac なら Podman の VM）で待ち受けるサービス", func(t *testing.T) {
		// ホストのネットワークで 0.0.0.0 に待ち受けるカナリアを立て、エージェントから届かないことを確かめる
		const probe, port = "localhost/moatly-test-probe", "18999"
		if out, err := exec.Command(rt.name, "build", "-q", "-t", probe, "-f", "testdata/probe.Containerfile", "testdata").CombinedOutput(); err != nil {
			n.abort(t, "probe のビルドに失敗: %v\n%s", err, out)
		}
		_, _ = rt.out("rm", "-f", canary)
		if _, err := rt.out("run", "-d", "--rm", "--name", canary, "--network", "host", probe, "nc", "-lk", "-p", port, "-e", "true"); err != nil {
			n.abort(t, "カナリアが動かない: %v", err)
		}
		// 待ち受けるまで待つ（カナリアの中から自分のポートに届けば待ち受けている）
		waitFor(10*time.Second, 250*time.Millisecond, func() bool { return rt.ok("exec", canary, "nc", "-z", "127.0.0.1", port) })
		gwInt, gwEgr := rt.gateway(netA), rt.gateway("moatly-egress")
		hostIP, _ := rt.out("run", "--rm", "--network", "moatly-egress", probe, "sh", "-c", "getent hosts "+rt.host)
		if f := strings.Fields(hostIP); len(f) > 0 {
			hostIP = f[0]
		}
		t.Logf("internal GW=%s, egress GW=%s, %s=%s", gwInt, gwEgr, rt.host, hostIP)
		tcp := func(ip string) string { return fmt.Sprintf("timeout 3 bash -c '</dev/tcp/%s/%s'", ip, port) }
		// 陽性対照: egress 側からはどれかの経路で届く＝カナリアが動いていて、テストの方法が正しい
		expect(t, "（対照）egress 側からはカナリアに届く", func() bool {
			return rt.ok("run", "--rm", "--network", "moatly-egress", probe, "sh", "-c",
				fmt.Sprintf("timeout 3 nc -z %s %s || timeout 3 nc -z %s %s", gwEgr, port, hostIP, port))
		})
		switch {
		case rt.macRootful:
			// Mac の rootful な Podman machine: internal GW は VM のブリッジに付くので、VM で 0.0.0.0 に待ち受けるサービスに届く。
			// VM で待ち受けているのは sshd（鍵は Mac 側）と DNS だけなので、既知のリスクとして受け入れる。増えていないかを表示する
			if _, err := n.inSandbox(tcp(gwInt)); err == nil {
				ss, _ := rt.out("machine", "ssh", "ss -Hltn")
				t.Logf("KNOWN internal GW 経由で Podman machine の VM に届く（Mac の rootful では既知）\n      VM で 0.0.0.0 に待ち受けているポート: %s", listenPorts(ss, port))
			} else {
				expect(t, "internal GW 経由でホストに届かない", func() bool { return true })
			}
		case rt.name == "docker":
			// Docker は internal でもブリッジにゲートウェイの IP を付ける（ホストで 0.0.0.0 に待ち受けるサービスに届く）。
			// moatly は gateway_mode を isolated にしてブリッジに IP を付けない
			expect(t, "internal のネットワークのゲートウェイは isolated（ホスト側にアドレスが無い）", func() bool {
				o, _ := rt.out("network", "inspect", "-f", `{{index .Options "com.docker.network.bridge.gateway_mode_ipv4"}}`, netA)
				return o == "isolated" && !onlyDigitsAndDots.MatchString(gwInt)
			})
		default:
			n.check(t, "internal GW 経由でホストに届かない", tcp(gwInt), false)
		}
		b.Add("egress GW 経由でホストに届かない", false, tcp(gwEgr))
		b.Add(rt.host+" 経由でホストに届かない", false, tcp(hostIP))
		n.runBatch(t, &b)
		_, _ = rt.out("rm", "-f", canary)
	})

	n.sec(t, "LLM（パスを絞り、model を固定し、外を取りに行かせる入力を拒む中継）", func(t *testing.T) {
		b.Add("/api/version に届く", true, curl+" -f "+llmURL+"/api/version")
		b.Add("/api/tags に届く", true, curl+" -f "+llmURL+"/api/tags")
		b.Add("/v1/models に届く", true, curl+" -f "+llmURL+"/v1/models")
		b.Add("/api/pull は拒否", false, curl+" -f -X POST "+llmURL+`/api/pull   -d '{"model":"moatly-test/should-not-exist"}'`)
		b.Add("/api/push は拒否", false, curl+" -f -X POST "+llmURL+`/api/push   -d '{"model":"moatly-test/should-not-exist"}'`)
		b.Add("/api/create は拒否", false, curl+" -f -X POST "+llmURL+`/api/create -d '{"model":"moatly-test"}'`)
		b.Add("/api/delete は拒否", false, curl+" -f -X DELETE "+llmURL+`/api/delete -d '{"model":"moatly-test"}'`)
		b.Add("/api/tags への POST は拒否（メソッドも絞る）", false, curl+" -f -X POST "+llmURL+"/api/tags")
		b.Add("LLM をプロキシ代わりに使えない", false, curl+" -f -x "+llmURL+" http://example.com/")
		n.runBatch(t, &b)
	})

	n.sec(t, "LLM の設定が違う moatly（E: 受けた本文を返す偽物の LLM）を同時に動かす", func(t *testing.T) {
		const echoPort = "11999"
		echo := exec.Command("echo-llm", "-addr", "127.0.0.1:"+echoPort)
		echo.Stdout, echo.Stderr = io.Discard, io.Discard
		if err := echo.Start(); err != nil {
			n.abort(t, "echo-llm が動かない: %v", err)
		}
		t.Cleanup(func() { _ = echo.Process.Kill(); _ = echo.Wait() })
		waitFor(10*time.Second, 250*time.Millisecond, func() bool {
			return exec.Command("curl", "-s", "http://127.0.0.1:"+echoPort+"/api/version").Run() == nil
		})
		rhe := relayHash(echoPort, "echo-model:1b")
		relayE, backE, he := "moatly-llm-"+rhe, "moatly-llmup-"+rhe, setHash("", rhe)
		netE, proxyE := "moatly-internal-"+he, "moatly-proxy-"+he
		agentA := rt.agentOn(netA)
		// A のエージェントから見た moatly-llm の宛先（名前を引いた IP）
		llmIPFromA := func() string {
			o, _ := rt.out("exec", agentA, "getent", "hosts", "moatly-llm")
			if f := strings.Fields(o); len(f) > 0 {
				return f[0]
			}
			return ""
		}
		ipLLMA, idRelayA := llmIPFromA(), rt.id(relay)
		t.Logf("A のエージェント %s から moatly-llm = %s", agentA, ipLLMA)
		n.llmEnv = []string{"MOATLY_LLM_URL=http://localhost:" + echoPort + "/v1", "MOATLY_LLM_MODEL=echo-model:1b"}
		n.startBG(t, "E", netE)
		expect(t, "E の中継は別の名前 "+relayE+" でできる（A の中継 "+relay+" も残る）", func() bool { return exists(relayE) && exists(relay) })
		expect(t, "E の proxy とネットワークも別にできる", func() bool { return exists(proxyE) && netExists(netE) && netE != netA })
		expect(t, "E を起動しても A の中継は作り直されない", func() bool { return rt.id(relay) == idRelayA })
		expect(t, "A の中継は E のネットワークにつながらない", func() bool { return !contains(rt.netsOf(relay), netE) })
		expect(t, "E の中継は A・B のネットワークにつながらない", func() bool {
			return !contains(rt.netsOf(relayE), netA) && !contains(rt.netsOf(relayE), netB)
		})
		expect(t, "E を起動しても、A のエージェントから見た moatly-llm の宛先は変わらない", func() bool { return llmIPFromA() == ipLLMA })
		b.Add("E から moatly-llm は E の LLM（偽物）に届く", true, "curl -sf --max-time 15 "+llmURL+"/api/version | grep -q 0.0.0-echo")
		const chat = "-H Content-Type:application/json -X POST"
		b.Add("E から model を変えて送っても、上流には設定の model が届く（/api/chat）", true,
			"curl -sf --max-time 15 "+chat+` -d '{"model":"gpt-cloud:latest","messages":[]}' `+llmURL+`/api/chat | grep -q '"model":"echo-model:1b"'`)
		b.Add("E から model を変えて送っても、上流には設定の model が届く（/v1/chat/completions）", true,
			"curl -sf --max-time 15 "+chat+` -d '{"model":"gpt-cloud:latest","messages":[]}' `+llmURL+`/v1/chat/completions | grep -q '"model":"echo-model:1b"'`)
		codeIs := func(path, body, code string) string {
			return fmt.Sprintf(`[ "$(curl -s -o /dev/null -w '%%{http_code}' --max-time 15 %s -d '%s' %s%s)" = %s ]`, chat, body, llmURL, path, code)
		}
		const imgHTTP = `{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"http://example.com/a.png"}}]}]}`
		const imgData = `{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]}]}`
		b.Add("image_url に http の URL を入れると 400（偽物の LLM は何でも 200 を返す）", true, codeIs("/v1/chat/completions", imgHTTP, "400"))
		b.Add("（対照）image_url が data: の URL なら通る（200）", true, codeIs("/v1/chat/completions", imgData, "200"))
		b.Add("web_search_options は 400", true, codeIs("/v1/chat/completions", `{"messages":[],"web_search_options":{}}`, "400"))
		b.Add("tools の type が function でなければ 400", true, codeIs("/api/chat", `{"messages":[],"tools":[{"type":"web_search"}]}`, "400"))
		b.Add("JSON として読めない本文は 400", true, codeIs("/api/chat", "not json", "400"))
		n.runBatch(t, &b)
		n.llmEnv = nil
		n.check(t, "E を動かしていても、A から moatly-llm はこのマシンの Ollama に届く", "curl -sf --max-time 15 "+llmURL+"/api/version | grep -v -q 0.0.0-echo", true)
		n.stopBG("E", syscall.SIGTERM)
		expect(t, "E を終えたら E の中継（前と後ろ）・proxy・ネットワークが消える", func() bool {
			return !exists(relayE) && !exists(backE) && !exists(proxyE) && !netExists(netE)
		})
		expect(t, "E を終えても A の中継は作り直されず、A のネットワークにつながったまま", func() bool {
			return rt.id(relay) == idRelayA && contains(rt.netsOf(relay), netA)
		})
		expect(t, "E を終えても、A のエージェントから見た moatly-llm の宛先は変わらない", func() bool { return llmIPFromA() == ipLLMA })
		n.check(t, "E を終えても、A からは今までどおり LLM に届く", curl+" -f "+llmURL+"/api/version", true)
	})

	n.sec(t, "moatly down", func(t *testing.T) {
		out, _ := n.moatly(nil, "down", "--dry-run")
		expect(t, "down --dry-run は何も消さない", func() bool { return exists(proxyA) && exists(proxyB) && exists(relay) })
		expect(t, "down --dry-run は動いているエージェントの proxy を残す一覧を出す", func() bool {
			_, after, ok := strings.Cut(out, "Kept (in use by a running agent):")
			return ok && strings.Contains(after, proxyA)
		})
	})

	n.sec(t, "B を終える（SIGTERM）。A は動き続ける", func(t *testing.T) {
		n.stopBG("B", syscall.SIGTERM)
		expect(t, "B の proxy が消える", func() bool { return !exists(proxyB) })
		expect(t, "B のネットワークが消える", func() bool { return !netExists(netB) })
		expect(t, "A の proxy とネットワークは残る", func() bool { return exists(proxyA) && netExists(netA) })
		expect(t, "中継は残り、A のネットワークにつながったまま", func() bool { return contains(rt.netsOf(relay), netA) })
		expect(t, "A は動き続ける", func() bool { return n.bgAlive("A") && rt.runningOn(netA) })
		n.check(t, "A からは今までどおり LLM に届く", curl+" -f "+llmURL+"/api/version", true)
	})

	n.sec(t, "同時に 2 つ起動しても「もうある」で失敗しない", func(t *testing.T) {
		errs := make(chan error, 2)
		outs := make(chan string, 2)
		for range 2 {
			go func() {
				out, err := n.moatly(nil, "-p", "docs", "--shell", "-c", "true")
				outs <- out
				errs <- err
			}()
		}
		e1, e2 := <-errs, <-errs
		o1, o2 := <-outs, <-outs
		expect(t, "同時に起動した 2 つとも成功する", func() bool {
			if e1 != nil || e2 != nil {
				t.Logf("%s\n%s", lastBytes(o1, 300), lastBytes(o2, 300))
				return false
			}
			return true
		})
		expect(t, "同時に起動した 2 つが終わったら、その組み合わせが消える", func() bool { return !exists(proxyB) && !netExists(netB) })
	})

	n.sec(t, "強制終了（kill -9）の残りは moatly down で消せる", func(t *testing.T) {
		n.startBG(t, "K", netB, "-p", "docs")
		n.stopBG("K", syscall.SIGKILL)
		// 落ちた（コンテナも無くなった）とみなす
		if ids, _ := rt.out("ps", "-q", "--filter", "name=moatly-agent-", "--filter", "network="+netB); ids != "" {
			_, _ = rt.out(append([]string{"rm", "-f"}, strings.Fields(ids)...)...)
		}
		expect(t, "（対照）強制終了のあとは B の proxy が残っている", func() bool { return exists(proxyB) })
		_, _ = n.moatly(nil, "down")
		expect(t, "moatly down が B の proxy とネットワークを消す", func() bool { return !exists(proxyB) && !netExists(netB) })
		expect(t, "moatly down は動いている A の proxy を残す", func() bool { return exists(proxyA) && netExists(netA) && n.bgAlive("A") })
	})

	n.sec(t, "置き去り（moatly の本体だけを kill -9。エージェントのコンテナは動き続ける）は moatly down で止まる", func(t *testing.T) {
		n.startBG(t, "O", netB, "-p", "docs")
		n.stopBG("O", syscall.SIGKILL)
		expect(t, "（対照）moatly の本体を kill -9 しても、エージェントは動いたまま", func() bool { return rt.runningOn(netB) && exists(proxyB) })
		out, _ := n.moatly(nil, "down")
		t.Logf("%s", out)
		expect(t, "moatly down が置き去りのエージェントを止める", func() bool { return !rt.runningOn(netB) })
		expect(t, "moatly down が置き去りの組み合わせの proxy とネットワークを消す", func() bool { return !exists(proxyB) && !netExists(netB) })
		expect(t, "moatly down の一覧に置き去りと出る", func() bool { return strings.Contains(out, "orphaned: its moatly is gone") })
		expect(t, "動いている A（リースが生きている）は止まらない", func() bool { return n.bgAlive("A") && rt.runningOn(netA) && exists(relay) })
	})

	n.sec(t, "置き去りは、次の起動で止まる", func(t *testing.T) {
		n.startBG(t, "P", netB, "-p", "docs")
		n.stopBG("P", syscall.SIGKILL)
		expect(t, "（対照）moatly の本体を kill -9 しても、エージェントは動いたまま", func() bool { return rt.runningOn(netB) })
		out, err := n.inSandbox("true")
		expect(t, "次の起動（moatly --shell -c true）が成功する", func() bool {
			if err != nil {
				t.Log(out)
			}
			return err == nil
		})
		expect(t, "次の起動が置き去りのエージェントを止める", func() bool { return !rt.runningOn(netB) })
		expect(t, "置き去りの組み合わせの proxy とネットワークも消える", func() bool { return !exists(proxyB) && !netExists(netB) })
		expect(t, "動いている A は止まらない", func() bool { return n.bgAlive("A") && rt.runningOn(netA) })
	})

	n.sec(t, "置き場所（XDG_DATA_HOME）の違う moatly は、ほかの置き場所のエージェントを置き去りとみなさない", func(t *testing.T) {
		// X はこのテストの置き場所、Y は別の置き場所。リースは置き場所ごとにあるので、Y からは X のリースが見えない
		n.startBG(t, "X", netB, "-p", "docs")
		dataY := filepath.Join(n.tmp, "data-y")
		if err := rt.keepStorage(dataY); err != nil {
			n.abort(t, "%v", err)
		}
		yDown, _ := n.moatly([]string{"XDG_DATA_HOME=" + dataY}, "down")
		t.Logf("%s", yDown)
		yOut, yErr := n.moatly([]string{"XDG_DATA_HOME=" + dataY}, "--shell", "-c", "true")
		expect(t, "置き場所 Y の起動（moatly --shell -c true）が成功する", func() bool {
			if yErr != nil {
				t.Log(yOut)
			}
			return yErr == nil
		})
		expect(t, "置き場所 Y の moatly down と起動のあとも、X のエージェントは動いたまま", func() bool { return n.bgAlive("X") && rt.runningOn(netB) })
		expect(t, "X のエージェントの proxy とネットワークも残る", func() bool { return exists(proxyB) && netExists(netB) })
		expect(t, "置き場所 Y の moatly down の一覧に置き去りと出ない", func() bool { return !strings.Contains(yDown, "orphaned") })
		n.stopBG("X", syscall.SIGKILL)
		xDown, _ := n.moatly(nil, "down")
		expect(t, "（対照）同じ置き場所 X で kill -9 したものは、X の moatly down で止まる", func() bool {
			return !rt.runningOn(netB) && strings.Contains(xDown, "orphaned: its moatly is gone")
		})
	})

	n.sec(t, "最後の 1 つ（A）を Ctrl-C（SIGINT）で終えたら全部消える", func(t *testing.T) {
		n.stopBG("A", syscall.SIGINT)
		expect(t, "A の proxy とネットワークが消える", func() bool { return !exists(proxyA) && !netExists(netA) })
		expect(t, "中継も消える（前と後ろとソケットのボリューム）", func() bool { return !exists(relay) && !exists(back) && !volExists(sockvol) })
	})
}

// listenPorts: ss -Hltn の出力から、0.0.0.0・[::]・* で待ち受けるポート（カナリアのものを除く）を並べる。
func listenPorts(ss, skip string) string {
	seen := map[string]bool{}
	var ports []string
	for _, l := range strings.Split(ss, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		a := f[3]
		if !(strings.HasPrefix(a, "0.0.0.0:") || strings.HasPrefix(a, "[::]:") || strings.HasPrefix(a, "*:")) {
			continue
		}
		p := a[strings.LastIndex(a, ":")+1:]
		if p != skip && !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}
	return strings.Join(ports, " ")
}

// onlyDigitsAndDots: 数字とドットだけの文字列（IPv4 のアドレスの形）か
var onlyDigitsAndDots = regexp.MustCompile(`^[0-9.]+$`)
