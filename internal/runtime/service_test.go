package runtime

// テストリスト（出口のコンテナ moatly-proxy・moatly-llm を起動する引数）
//   [x] 常駐する（-d・--restart unless-stopped）。--rm は付かない
//   [x] 柵の引数（--cap-drop ALL・no-new-privileges・--read-only・--tmpfs /tmp・--pids-limit）は必ず付く
//   [x] 指定したネットワーク（internal と egress）につながる。moatly- の形でない名前・指定なしはエラー
//   [x] capability を足さない（--cap-add が付かない。今の中継は足すものが無い）。Podman・Docker 共通
//   [x] ラベルは --label k=v。キーが moatly. で始まらなければエラー
//   [x] マウントは検査され、readonly で付く
//   [x] Podman はマウントに共有のラベルの付け直し（relabel=shared）を付ける。Docker には付けない（中継のキーのファイルを読めるように）
//   [x] Podman はホストのプロキシを引き継がない。プロキシの環境変数を明示する
//   [x] ホストへの名前: Podman は host.containers.internal、Docker は host.docker.internal
//   [x] Docker でホストに届く必要があるときは --add-host host.docker.internal:host-gateway（Linux の Docker 用）
//   [x] 別名（Aliases）は、そのネットワークの上だけに付く。Podman は net:alias=a、Docker は name=net,alias=a
//   [x] 別名の名前の形が不正、またはつながないネットワークの別名はエラー
//   [x] 名前付きボリューム（中継のソケット）は type=volume で付き、Writable でなければ readonly。Podman・Docker 共通。名前とパスの形が不正ならエラー
//   [x] ホストの loopback に届く要求（HostLoopback）は、Podman ではそのコンテナだけの pasta（--map-host-loopback 169.254.1.2）で動く。ほかのネットワークとは一緒に指定できない
//   [x] Docker では HostLoopback はエラー（pasta が無い。ネットワークの指定が無いことでも落ちるが、明示して拒む）
// ほかの命令の引数
//   [x] egress のネットワークを作る（--internal なし）
//   [x] イメージを作るときにラベルを付ける
//   [x] イメージのラベルを読む: Podman は .Labels、Docker は .Config.Labels
//   [x] コンテナの状態とラベルを読む（.State.Running と .Config.Labels）
//   [x] ネットワークのサブネットと internal かどうかを読む
//   [x] Docker では、internal でもゲートウェイが isolated でなければ internal と読まない（古い moatly が作ったネットワークを使わない）

import (
	"slices"
	"strings"
	"testing"
	"text/template"

	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

func baseService() ServiceRequest {
	return ServiceRequest{
		Name:     "moatly-proxy",
		Image:    "localhost/moatly-proxy",
		Networks: []string{"moatly-egress", sandbox.NetworkInternal},
		Env:      map[string]string{"ALLOW_SUBNET": "10.89.0.0/24"},
		Labels:   map[string]string{"moatly.hash": "abc"},
	}
}

func mustServiceArgs(t *testing.T, rt Runtime, req ServiceRequest) []string {
	t.Helper()
	args, err := rt.ServiceArgs(req)
	if err != nil {
		t.Fatalf("ServiceArgs() error = %v", err)
	}
	return args
}

func TestServiceArgs_常駐しrmは付かない(t *testing.T) {
	args := mustServiceArgs(t, Podman{}, baseService())
	if args[0] != "run" || !slices.Contains(args, "-d") || !hasPair(args, "--restart", "unless-stopped") {
		t.Errorf("args = %q, want run -d --restart unless-stopped", args)
	}
	if slices.Contains(args, "--rm") {
		t.Errorf("args = %q, want --rm なし", args)
	}
	if args[len(args)-1] != "localhost/moatly-proxy" || !hasPair(args, "--name", "moatly-proxy") {
		t.Errorf("args = %q, want 最後がイメージ・--name", args)
	}
}

func TestServiceArgs_柵の引数は必ず付く(t *testing.T) {
	args := mustServiceArgs(t, Podman{}, baseService())
	for _, p := range [][2]string{
		{"--cap-drop", "ALL"},
		{"--security-opt", "no-new-privileges"},
		{"--tmpfs", "/tmp"},
		{"--pids-limit", "512"},
	} {
		if !hasPair(args, p[0], p[1]) {
			t.Errorf("args = %q, want %s %s", args, p[0], p[1])
		}
	}
	if !slices.Contains(args, "--read-only") {
		t.Errorf("args = %q, want --read-only", args)
	}
}

func TestServiceArgs_指定したネットワークにつながり形の違う名前はエラー(t *testing.T) {
	args := mustServiceArgs(t, Podman{}, baseService())
	if !hasPair(args, "--network", "moatly-egress") || !hasPair(args, "--network", sandbox.NetworkInternal) {
		t.Errorf("args = %q, want 両方の --network", args)
	}
	for _, nets := range [][]string{nil, {"host"}, {"moatly-egress", "bridge"}} {
		req := baseService()
		req.Networks = nets
		if args, err := (Podman{}).ServiceArgs(req); err == nil {
			t.Errorf("Networks %q: ServiceArgs() = %q, want エラー", nets, args)
		}
	}
}

func TestServiceArgs_名前やイメージが引数に見えるとエラー(t *testing.T) {
	for _, mod := range []func(*ServiceRequest){
		func(r *ServiceRequest) { r.Name = "--privileged" },
		func(r *ServiceRequest) { r.Name = "" },
		func(r *ServiceRequest) { r.Image = "-v/:/host" },
	} {
		req := baseService()
		mod(&req)
		if args, err := (Podman{}).ServiceArgs(req); err == nil {
			t.Errorf("ServiceArgs() = %q, want エラー", args)
		}
	}
}

func TestServiceArgs_出口のコンテナにはcapabilityを足さない(t *testing.T) {
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		args := mustServiceArgs(t, rt, baseService())
		if slices.Contains(args, "--cap-add") {
			t.Errorf("%T: args = %q, want --cap-add なし", rt, args)
		}
	}
}

func TestServiceArgs_ラベルはlabelで出てキーはmoatlyで始まる(t *testing.T) {
	args := mustServiceArgs(t, Podman{}, baseService())
	if !hasPair(args, "--label", "moatly.hash=abc") {
		t.Errorf("args = %q, want --label moatly.hash=abc", args)
	}
	for _, k := range []string{"hash", "", "moatly.", "moatly.a=b", "moatly.a b"} {
		req := baseService()
		req.Labels = map[string]string{k: "v"}
		if args, err := (Podman{}).ServiceArgs(req); err == nil {
			t.Errorf("label %q: ServiceArgs() = %q, want エラー", k, args)
		}
	}
}

func TestServiceArgs_マウントは検査されて読み取り専用で付く(t *testing.T) {
	req := baseService()
	req.Mounts = []sandbox.Mount{{Source: "/Users/alice/.local/share/moatly/secrets/llm-key", Target: "/run/secrets/llm-key"}}
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		args := mustServiceArgs(t, rt, req)
		if !slices.Contains(mountOpts(args, "/run/secrets/llm-key"), "readonly") {
			t.Errorf("%T: args = %q, want readonly の --mount", rt, args)
		}
	}
	req.Mounts = []sandbox.Mount{{Source: "/var/run/docker.sock", Target: "/s"}}
	if args, err := (Podman{}).ServiceArgs(req); err == nil {
		t.Errorf("ServiceArgs() = %q, want エラー", args)
	}
}

func TestServiceArgs_環境変数は値付きで出てプロキシの変数を明示する(t *testing.T) {
	args := mustServiceArgs(t, Podman{}, baseService())
	if !hasPair(args, "-e", "ALLOW_SUBNET=10.89.0.0/24") || !hasPair(args, "-e", "HTTPS_PROXY=") {
		t.Errorf("args = %q, want -e ALLOW_SUBNET=… と -e HTTPS_PROXY=", args)
	}
	if !slices.Contains(args, "--http-proxy=false") {
		t.Errorf("args = %q, want --http-proxy=false", args)
	}
	if slices.Contains(mustServiceArgs(t, Docker{}, baseService()), "--http-proxy=false") {
		t.Error("Docker に --http-proxy=false が付いた")
	}
}

func TestHostName_ランタイムごとにホストへの名前が決まる(t *testing.T) {
	if got := (Podman{}).HostName(); got != "host.containers.internal" {
		t.Errorf("Podman HostName() = %q", got)
	}
	if got := (Docker{}).HostName(); got != "host.docker.internal" {
		t.Errorf("Docker HostName() = %q", got)
	}
}

func TestServiceArgs_Dockerでホストに届く必要があればaddhostを付ける(t *testing.T) {
	req := baseService()
	req.HostAccess = true
	if args := mustServiceArgs(t, Docker{}, req); !slices.Contains(args, "--add-host=host.docker.internal:host-gateway") {
		t.Errorf("Docker args = %q, want --add-host=host.docker.internal:host-gateway", args)
	}
	if args := mustServiceArgs(t, Docker{}, baseService()); slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--add-host") }) {
		t.Errorf("Docker args = %q, want HostAccess なしでは --add-host なし", args)
	}
	if args := mustServiceArgs(t, Podman{}, req); slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--add-host") }) {
		t.Errorf("Podman args = %q, want --add-host なし（host.containers.internal は Podman が入れる）", args)
	}
}

func TestEgressNetworkCreateArgs_外に出られるネットワークを作る(t *testing.T) {
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		args, err := rt.EgressNetworkCreateArgs("moatly-egress")
		if err != nil || !slices.Equal(args, []string{"network", "create", "moatly-egress"}) {
			t.Errorf("args = %q, %v", args, err)
		}
		if args, err := rt.EgressNetworkCreateArgs("host"); err == nil {
			t.Errorf("args = %q, want エラー", args)
		}
	}
}

func TestBuildArgs_ラベルを付けてイメージを作る(t *testing.T) {
	req := BuildRequest{Tag: "localhost/moatly-agent", File: "/tmp/x/Containerfile", Context: "/tmp/x", Labels: map[string]string{"moatly.hash": "h1"}}
	args, err := (Podman{}).BuildArgs(req)
	if err != nil || !hasPair(args, "--label", "moatly.hash=h1") || args[len(args)-1] != "/tmp/x" {
		t.Errorf("args = %q, %v", args, err)
	}
	req.Labels = map[string]string{"x": "y"}
	if args, err := (Podman{}).BuildArgs(req); err == nil {
		t.Errorf("args = %q, want エラー", args)
	}
}

func TestImageLabelArgs_Podmanは直下のLabelsDockerはConfigのLabelsを読む(t *testing.T) {
	p := (Podman{}).ImageLabelArgs("localhost/moatly-agent", "moatly.hash")
	want := []string{"image", "inspect", "--format", `{{index .Labels "moatly.hash"}}`, "localhost/moatly-agent"}
	if !slices.Equal(p, want) {
		t.Errorf("Podman = %q, want %q", p, want)
	}
	d := (Docker{}).ImageLabelArgs("localhost/moatly-agent", "moatly.hash")
	want[3] = `{{index .Config.Labels "moatly.hash"}}`
	if !slices.Equal(d, want) {
		t.Errorf("Docker = %q, want %q", d, want)
	}
}

func TestContainerStateArgs_動いているかとラベルを読む(t *testing.T) {
	want := []string{"container", "inspect", "--format", `{{.State.Running}} {{index .Config.Labels "moatly.hash"}}`, "moatly-llm"}
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		if got := rt.ContainerStateArgs("moatly-llm", "moatly.hash"); !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestNetworkInspectArgs_internalかどうかとサブネットを読む(t *testing.T) {
	p := (Podman{}).NetworkInspectArgs("moatly-internal")
	if !slices.Equal(p, []string{"network", "inspect", "--format", `{{.Internal}} {{range .Subnets}}{{.Subnet}} {{end}}`, "moatly-internal"}) {
		t.Errorf("Podman = %q", p)
	}
}

func TestServiceArgs_別名はそのネットワークの上だけに付く(t *testing.T) {
	req := baseService()
	req.Networks = []string{"moatly-egress", "moatly-internal-0123456789ab"}
	req.Aliases = map[string]string{"moatly-internal-0123456789ab": "moatly-proxy"}
	p := mustServiceArgs(t, Podman{}, req)
	if !hasPair(p, "--network", "moatly-internal-0123456789ab:alias=moatly-proxy") || !hasPair(p, "--network", "moatly-egress") {
		t.Errorf("podman args = %q, want internal にだけ別名", p)
	}
	d := mustServiceArgs(t, Docker{}, req)
	if !hasPair(d, "--network", "name=moatly-internal-0123456789ab,alias=moatly-proxy") || !hasPair(d, "--network", "moatly-egress") {
		t.Errorf("docker args = %q, want internal にだけ別名", d)
	}
}

func TestServiceArgs_別名の形が不正かつながないネットワークの別名はエラー(t *testing.T) {
	for _, aliases := range []map[string]string{
		{"moatly-internal": "bad,alias"},
		{"moatly-internal": "-x"},
		{"moatly-other": "moatly-proxy"},
	} {
		req := baseService()
		req.Aliases = aliases
		if _, err := (Podman{}).ServiceArgs(req); err == nil {
			t.Errorf("aliases %q: want エラー", aliases)
		}
	}
}

// renderDockerInspect は、Docker の network inspect の --format を、docker が返す形のデータで評価する。
func renderDockerInspect(t *testing.T, data map[string]any) string {
	t.Helper()
	args := (Docker{}).NetworkInspectArgs("moatly-internal-0123456789ab")
	i := slices.Index(args, "--format")
	if i < 0 {
		t.Fatalf("args = %q, want --format", args)
	}
	tmpl, err := template.New("f").Parse(args[i+1])
	if err != nil {
		t.Fatalf("format %q: %v", args[i+1], err)
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, data); err != nil {
		t.Fatalf("format %q: %v", args[i+1], err)
	}
	return b.String()
}

func TestNetworkInspectArgs_Dockerはゲートウェイがisolatedでなければinternalと読まない(t *testing.T) {
	ipam := map[string]any{"Config": []map[string]any{{"Subnet": "172.18.0.0/16"}}}
	isolated := map[string]string{"com.docker.network.bridge.gateway_mode_ipv4": "isolated"}
	for _, c := range []struct {
		name string
		data map[string]any
		want string
	}{
		{"internal で isolated", map[string]any{"Internal": true, "Options": isolated, "IPAM": ipam}, "true 172.18.0.0/16 "},
		{"internal だが isolated でない", map[string]any{"Internal": true, "Options": map[string]string{}, "IPAM": ipam}, "false 172.18.0.0/16 "},
		{"internal だが Options が無い", map[string]any{"Internal": true, "IPAM": ipam}, "false 172.18.0.0/16 "},
		{"internal でない", map[string]any{"Internal": false, "Options": isolated, "IPAM": ipam}, "false 172.18.0.0/16 "},
	} {
		if got := renderDockerInspect(t, c.data); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestServiceArgs_Podmanはマウントに共有のラベルの付け直しを付けDockerには付けない(t *testing.T) {
	req := baseService()
	req.Mounts = []sandbox.Mount{{Source: "/Users/alice/.local/share/moatly/secrets/llm-key", Target: "/run/secrets/llm-key"}}
	if opts := mountOpts(mustServiceArgs(t, Podman{}, req), "/run/secrets/llm-key"); !slices.Contains(opts, "relabel=shared") {
		t.Errorf("Podman: mount = %q, want relabel=shared", opts)
	}
	if opts := mountOpts(mustServiceArgs(t, Docker{}, req), "/run/secrets/llm-key"); slices.Contains(opts, "relabel=shared") {
		t.Errorf("Docker: mount = %q, want relabel なし", opts)
	}
}

func TestServiceArgs_名前付きボリュームはWritableでなければ読み取り専用で付く(t *testing.T) {
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		req := baseService()
		req.Volumes = []Volume{
			{Name: "moatly-llmsock-abc", Target: "/run/moatly-llm", Writable: true},
			{Name: "moatly-other", Target: "/run/other"},
		}
		args := mustServiceArgs(t, rt, req)
		for _, want := range []string{"type=volume,src=moatly-llmsock-abc,dst=/run/moatly-llm", "type=volume,src=moatly-other,dst=/run/other,readonly"} {
			if !hasPair(args, "--mount", want) {
				t.Errorf("%T args = %q, want --mount %s", rt, args, want)
			}
		}
	}
	bad := []Volume{{Name: "-x", Target: "/run/a"}, {Name: "a,b", Target: "/run/a"}, {Name: "a", Target: "run/a"}, {Name: "a", Target: "/run/a,readonly=false"}}
	for _, v := range bad {
		req := baseService()
		req.Volumes = []Volume{v}
		if _, err := (Podman{}).ServiceArgs(req); err == nil {
			t.Errorf("volume %+v はエラーになるべき", v)
		}
	}
}

func TestServiceArgs_HostLoopbackはPodmanではそのコンテナだけのpastaで動く(t *testing.T) {
	req := baseService()
	req.Networks = nil
	req.HostLoopback = true
	args := mustServiceArgs(t, Podman{}, req)
	if !hasPair(args, "--network", "pasta:--map-host-loopback,169.254.1.2") {
		t.Errorf("args = %q, want --network pasta:--map-host-loopback,169.254.1.2", args)
	}
	if n := strings.Count(strings.Join(args, " "), "--network"); n != 1 {
		t.Errorf("args = %q, want --network は 1 つ", args)
	}
	// ほかのネットワークと一緒には指定できない
	req.Networks = []string{"moatly-egress"}
	if _, err := (Podman{}).ServiceArgs(req); err == nil {
		t.Error("HostLoopback とネットワークを一緒に指定してもエラーにならない")
	}
}

func TestServiceArgs_DockerではHostLoopbackはエラー(t *testing.T) {
	req := baseService()
	req.Networks = nil
	req.HostLoopback = true
	if _, err := (Docker{}).ServiceArgs(req); err == nil {
		t.Error("Docker で HostLoopback がエラーにならない")
	}
}
