package runtime

// テストリスト（起動の要求を podman run / docker run の引数に直す）
//   [x] 読み取り専用のマウントは readonly 付きの --mount になる。書けるマウントには付かない
//   [x] ネットワークは Spec.Networks のものだけ。指定がなければエラー
//   [x] --cap-drop ALL・no-new-privileges・--read-only・--rm・--tmpfs /tmp は必ず付く
//   [x] Env は -e KEY=VALUE だけ。--env-host・--env-file・値のない -e は出ない
//   [x] Env のキーが空・= や * を含むときはエラー
//   [x] Podman はホストのプロキシの環境変数を引き継がない（--http-proxy=false）
//   [x] / やソケット・/proc などのマウントはエラー
//   [x] 相対パスや , を含むパスのマウントはエラー
//   [x] TTY のときだけ -it
//   [x] 名前・イメージ・コマンドが正しい位置に出る。イメージが空や - 始まりはエラー
//   [x] Docker も同じ柵の引数を出す。docker にない --http-proxy は付けない
//   [x] イメージを作る引数（build）。タグが空や - 始まり、パスが相対ならエラー
//   [x] ネットワークを作る引数（--internal 付き）。名前が moatly- の形でなければエラー
//   [x] Docker の internal のネットワークはゲートウェイを isolated にする（ブリッジに IP を付けず、ホストで待ち受けるサービスに届かせない）
//   [x] --pids-limit 512 を必ず付ける（fork bomb から手元のマシンを守る）
//   [x] プロキシの環境変数（大文字・小文字の 10 個）は必ず -e で明示する。値は Env にあればそれ、なければ空
//       （docker は ~/.docker/config.json のプロキシを、-e で指定済みでない変数にだけ入れる）
//   [x] ネットワークは moatly- で始まり、後ろが英小文字・数字・- だけの名前だけを許す
//   [x] エージェントのコンテナは --init で起動する（PID 1 でシグナルとゾンビを扱う。coreutils の timeout が PID 1 だと 125 で失敗した）
//   [x] イメージを作る引数に --build-arg KEY=VALUE を名前の順に足す。名前が不正ならエラー
//   [x] User を指定すると --user で渡す。uid[:gid] の数字の形でなければエラー
//   [x] Labels を --label k=v で渡す（エージェントのリースの印）。キーが moatly. の形でなければエラー
//   [x] Podman はホストのマウントに SELinux の共有のラベルの付け直し（relabel=shared）を付ける（読み取り専用でも書けるマウントでも）
//   [x] Docker のマウントには relabel を付けない（docker の --mount はこの指定を受け付けない）
//   [x] KeepID なら Podman は --userns=keep-id:uid=U,gid=G を付ける（U・G は User から。ホストの利用者をコンテナの中の User に対応させる）
//   [x] KeepID でなければ --userns は付かない
//   [x] KeepID で User が uid:gid の形でなければエラー
//   [x] Docker で KeepID ならエラー（docker に keep-id は無い）
// 書かなかったもの（今の実装で最初から通るため。入力の検査のテストで担保）
//   書けるマウントには readonly が付かない
//   --privileged・--network host・--pid host・docker.sock はどんな入力でも出ない

import (
	"slices"
	"strings"
	"testing"

	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// baseRequest は、ふつうに起動するときの要求。
func baseRequest() RunRequest {
	return RunRequest{
		Spec: sandbox.Spec{
			Mounts:   []sandbox.Mount{{Source: "/Users/alice/data/case1", Target: "/work", ReadOnly: true}},
			Networks: []string{sandbox.NetworkInternal},
		},
		Name:    "moatly-case1",
		Image:   "localhost/moatly-goose:latest",
		Command: []string{"goose", "session"},
	}
}

func mustRunArgs(t *testing.T, rt Runtime, req RunRequest) []string {
	t.Helper()
	args, err := rt.RunArgs(req)
	if err != nil {
		t.Fatalf("RunArgs() error = %v", err)
	}
	return args
}

// hasPair は args の中に flag と value が並んでいるか。
func hasPair(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

func TestRunArgs_読み取り専用のマウントはreadonly付きのmountになる(t *testing.T) {
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		args := mustRunArgs(t, rt, baseRequest())
		if !slices.Contains(mountOpts(args, "/work"), "readonly") {
			t.Errorf("%T: args = %q, want readonly の --mount", rt, args)
		}
	}
}

// mountOpts は、args の中で dst へマウントする --mount の値を , で分けたもの。無ければ nil。
func mountOpts(args []string, dst string) []string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] != "--mount" {
			continue
		}
		opts := strings.Split(args[i+1], ",")
		if slices.Contains(opts, "dst="+dst) {
			return opts
		}
	}
	return nil
}

func TestRunArgs_Podmanはホストのマウントに共有のラベルの付け直しを付ける(t *testing.T) {
	req := baseRequest()
	req.Spec.Mounts = append(req.Spec.Mounts, sandbox.Mount{Source: "/Users/alice/.local/share/moatly/sessions/s", Target: "/home/agent/.local/share/goose"})
	args := mustRunArgs(t, Podman{}, req)
	for _, dst := range []string{"/work", "/home/agent/.local/share/goose"} {
		if !slices.Contains(mountOpts(args, dst), "relabel=shared") {
			t.Errorf("args = %q, want %s の --mount に relabel=shared", args, dst)
		}
	}
}

func TestRunArgs_Dockerのマウントにはラベルの付け直しを付けない(t *testing.T) {
	args := mustRunArgs(t, Docker{}, baseRequest())
	for _, o := range mountOpts(args, "/work") {
		if strings.HasPrefix(o, "relabel") || o == "z" || o == "Z" {
			t.Errorf("args = %q, want relabel なし（docker の --mount は受け付けない）", args)
		}
	}
}

func TestRunArgs_ネットワークはSpecのものだけがnetworkで出る(t *testing.T) {
	args := mustRunArgs(t, Podman{}, baseRequest())
	if !hasPair(args, "--network", sandbox.NetworkInternal) {
		t.Errorf("args = %q, want --network %s", args, sandbox.NetworkInternal)
	}
}

func TestRunArgs_ネットワークの指定がなければエラーになる(t *testing.T) {
	req := baseRequest()
	req.Spec.Networks = nil
	if args, err := (Podman{}).RunArgs(req); err == nil {
		t.Errorf("RunArgs() = %q, want エラー（初期値のネットワークは外に出られる）", args)
	}
}

// deniedNetworkNames は、許さないネットワークの名前。ランタイムの特別な名前・書き方と、moatly- の形でないもの。
var deniedNetworkNames = []string{
	"host", "bridge", "podman", "default", "none", "slirp4netns", "pasta", "private",
	"container:other", "ns:/proc/1/ns/net", "pasta:-T,8080", "--privileged", "",
	"mynet", "moatly-", "moatly", "moatly_x", "moatly-X", "Moatly-x", "moatly-a.b", "moatly-a:b", "x-moatly-a",
}

func TestRunArgs_ネットワークはmoatlyで始まる小文字と数字とハイフンの名前だけを許す(t *testing.T) {
	for _, n := range []string{"moatly-internal", "moatly-egress-2", "moatly-0"} {
		req := baseRequest()
		req.Spec.Networks = []string{n}
		if _, err := (Podman{}).RunArgs(req); err != nil {
			t.Errorf("%q: RunArgs() error = %v, want 許す", n, err)
		}
	}
	for _, n := range deniedNetworkNames {
		t.Run(n, func(t *testing.T) {
			req := baseRequest()
			req.Spec.Networks = []string{sandbox.NetworkInternal, n}
			if args, err := (Podman{}).RunArgs(req); err == nil {
				t.Errorf("RunArgs() = %q, want エラー", args)
			}
		})
	}
}

func TestRunArgs_権限を落とす引数はSpecの値によらず必ず付く(t *testing.T) {
	req := baseRequest() // Spec の DropAllCapabilities などは false のまま
	args := mustRunArgs(t, Podman{}, req)
	for _, p := range [][2]string{
		{"--cap-drop", "ALL"},
		{"--security-opt", "no-new-privileges"},
		{"--tmpfs", "/tmp"},
	} {
		if !hasPair(args, p[0], p[1]) {
			t.Errorf("args = %q, want %s %s", args, p[0], p[1])
		}
	}
	for _, f := range []string{"--read-only", "--rm"} {
		if !contains(args, f) {
			t.Errorf("args = %q, want %s", args, f)
		}
	}
}

func contains(args []string, s string) bool {
	for _, a := range args {
		if a == s {
			return true
		}
	}
	return false
}

func TestRunArgs_EnvはKEY_VALUEの形でeで出る(t *testing.T) {
	req := baseRequest()
	req.Env = map[string]string{"GOOSE_PROVIDER": "ollama", "EMPTY": ""}
	args := mustRunArgs(t, Podman{}, req)
	if !hasPair(args, "-e", "GOOSE_PROVIDER=ollama") {
		t.Errorf("args = %q, want -e GOOSE_PROVIDER=ollama", args)
	}
	if !hasPair(args, "-e", "EMPTY=") {
		t.Errorf("args = %q, want 空の値も -e EMPTY= で出る（値のない -e はホストから引き継いでしまう）", args)
	}
}

func TestRunArgs_Envのキーが空や不正な文字を含むときはエラーになる(t *testing.T) {
	// = を含むと値の位置がずれ、* で終わると podman はホストの環境変数を引き継ぐ
	for _, k := range []string{"", "A=B", "AWS_*", "*", "-e", "A B"} {
		t.Run(k, func(t *testing.T) {
			req := baseRequest()
			req.Env = map[string]string{k: "x"}
			if args, err := (Podman{}).RunArgs(req); err == nil {
				t.Errorf("RunArgs() = %q, want エラー", args)
			}
		})
	}
}

func TestRunArgs_Podmanはホストのプロキシの環境変数を引き継がない(t *testing.T) {
	// podman run は初期値で http_proxy などをホストから渡す（--http-proxy の初期値は true）
	args := mustRunArgs(t, Podman{}, baseRequest())
	if !contains(args, "--http-proxy=false") {
		t.Errorf("args = %q, want --http-proxy=false", args)
	}
}

func TestRunArgs_柵を壊すマウントはエラーになる(t *testing.T) {
	for _, src := range []string{
		"/", "/var/run/docker.sock", "/run/podman/podman.sock", "/var/run", "/run",
		"/Users/alice/.local/share/containers/podman/machine/podman.sock",
		"/proc", "/proc/1/root", "/sys", "/dev", "/etc", "/private/var/run/docker.sock",
		"/var/run/../run/docker.sock",
	} {
		t.Run(src, func(t *testing.T) {
			req := baseRequest()
			req.Spec.Mounts = append(req.Spec.Mounts, sandbox.Mount{Source: src, Target: "/x", ReadOnly: true})
			if args, err := (Podman{}).RunArgs(req); err == nil {
				t.Errorf("RunArgs() = %q, want エラー", args)
			}
		})
	}
}

func TestRunArgs_書き方のおかしいマウントはエラーになる(t *testing.T) {
	// , は --mount の区切りなので、readonly を打ち消す指定を紛れ込ませられる
	for _, m := range []sandbox.Mount{
		{Source: "data/case1", Target: "/work"},
		{Source: "", Target: "/work"},
		{Source: "/Users/alice/a,readonly=false", Target: "/work", ReadOnly: true},
		{Source: "/Users/alice/a", Target: "/work,readonly=false", ReadOnly: true},
		{Source: "/Users/alice/a\nb", Target: "/work"},
		{Source: "/Users/alice/a", Target: "work"},
		{Source: "/Users/alice/a", Target: "/"},
		{Source: "/Users/alice/a", Target: "/proc"},
	} {
		t.Run(m.Source+"->"+m.Target, func(t *testing.T) {
			req := baseRequest()
			req.Spec.Mounts = []sandbox.Mount{m}
			if args, err := (Podman{}).RunArgs(req); err == nil {
				t.Errorf("RunArgs() = %q, want エラー", args)
			}
		})
	}
}

func TestRunArgs_TTYのときだけitが付く(t *testing.T) {
	req := baseRequest()
	if args := mustRunArgs(t, Podman{}, req); contains(args, "-it") {
		t.Errorf("TTY=false: args = %q, want -it なし", args)
	}
	req.TTY = true
	if args := mustRunArgs(t, Podman{}, req); !contains(args, "-it") {
		t.Errorf("TTY=true: args = %q, want -it", args)
	}
}

func TestRunArgs_runから始まり名前の後ろにイメージとコマンドが続く(t *testing.T) {
	args := mustRunArgs(t, Podman{}, baseRequest())
	if args[0] != "run" {
		t.Errorf("args[0] = %q, want run", args[0])
	}
	if !hasPair(args, "--name", "moatly-case1") {
		t.Errorf("args = %q, want --name moatly-case1", args)
	}
	tail := args[len(args)-3:]
	want := []string{"localhost/moatly-goose:latest", "goose", "session"}
	if strings.Join(tail, " ") != strings.Join(want, " ") {
		t.Errorf("末尾 = %q, want %q（イメージとコマンドが最後）", tail, want)
	}
}

func TestRunArgs_イメージや名前が空や引数に見えるときはエラーになる(t *testing.T) {
	for _, tc := range []struct{ name, image string }{
		{"moatly-case1", ""},
		{"moatly-case1", "--privileged"},
		{"", "localhost/moatly-goose:latest"},
		{"--privileged", "localhost/moatly-goose:latest"},
		{"a b", "localhost/moatly-goose:latest"},
	} {
		t.Run(tc.name+" "+tc.image, func(t *testing.T) {
			req := baseRequest()
			req.Name, req.Image = tc.name, tc.image
			if args, err := (Podman{}).RunArgs(req); err == nil {
				t.Errorf("RunArgs() = %q, want エラー", args)
			}
		})
	}
}

func TestRunArgs_Dockerも同じ柵の引数を出しhttp_proxyは付けない(t *testing.T) {
	args := mustRunArgs(t, Docker{}, baseRequest())
	if contains(args, "--http-proxy=false") {
		t.Errorf("args = %q, want --http-proxy なし（docker にない引数）", args)
	}
	for _, p := range [][2]string{{"--cap-drop", "ALL"}, {"--security-opt", "no-new-privileges"}, {"--network", sandbox.NetworkInternal}} {
		if !hasPair(args, p[0], p[1]) {
			t.Errorf("args = %q, want %s %s", args, p[0], p[1])
		}
	}
}

func TestBuildArgs_タグとContainerfileとコンテキストからbuildの引数を作る(t *testing.T) {
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		args, err := rt.BuildArgs(BuildRequest{Tag: "localhost/moatly-goose:latest", File: "/tmp/ctx/Containerfile", Context: "/tmp/ctx"})
		if err != nil {
			t.Fatalf("%T: BuildArgs() error = %v", rt, err)
		}
		want := "build -t localhost/moatly-goose:latest -f /tmp/ctx/Containerfile /tmp/ctx"
		if got := strings.Join(args, " "); got != want {
			t.Errorf("%T: args = %q, want %q", rt, got, want)
		}
	}
}

func TestBuildArgs_タグが空や引数に見えるかパスが相対のときはエラーになる(t *testing.T) {
	ok := BuildRequest{Tag: "localhost/moatly-goose:latest", File: "/tmp/ctx/Containerfile", Context: "/tmp/ctx"}
	for name, mod := range map[string]func(*BuildRequest){
		"タグが空":         func(r *BuildRequest) { r.Tag = "" },
		"タグが-始まり":      func(r *BuildRequest) { r.Tag = "--network=host" },
		"Fileが相対":      func(r *BuildRequest) { r.File = "Containerfile" },
		"Contextが相対":   func(r *BuildRequest) { r.Context = "ctx" },
		"Contextが-始まり": func(r *BuildRequest) { r.Context = "-" },
	} {
		t.Run(name, func(t *testing.T) {
			req := ok
			mod(&req)
			if args, err := (Podman{}).BuildArgs(req); err == nil {
				t.Errorf("BuildArgs() = %q, want エラー", args)
			}
		})
	}
}

func TestNetworkCreateArgs_外への経路がないinternalのネットワークを作る(t *testing.T) {
	for _, rt := range []Runtime{Podman{}} {
		args, err := rt.NetworkCreateArgs(sandbox.NetworkInternal)
		if err != nil {
			t.Fatalf("%T: NetworkCreateArgs() error = %v", rt, err)
		}
		want := "network create --internal " + sandbox.NetworkInternal
		if got := strings.Join(args, " "); got != want {
			t.Errorf("%T: args = %q, want %q", rt, got, want)
		}
	}
}

func TestNetworkCreateArgs_moatlyの形でない名前はエラーになる(t *testing.T) {
	for _, n := range deniedNetworkNames {
		t.Run(n, func(t *testing.T) {
			if args, err := (Podman{}).NetworkCreateArgs(n); err == nil {
				t.Errorf("NetworkCreateArgs() = %q, want エラー", args)
			}
		})
	}
}

func TestRunArgs_pids_limitを必ず付ける(t *testing.T) {
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		if args := mustRunArgs(t, rt, baseRequest()); !hasPair(args, "--pids-limit", "512") {
			t.Errorf("%T: args = %q, want --pids-limit 512", rt, args)
		}
	}
}

// proxyKeys は、ランタイムがホストから持ち込みうるプロキシの環境変数。
var proxyKeys = []string{
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY", "FTP_PROXY",
	"http_proxy", "https_proxy", "no_proxy", "all_proxy", "ftp_proxy",
}

// envValues は、args の -e KEY=VALUE を、キーごとに出た値の一覧にする。
func envValues(args []string) map[string][]string {
	got := map[string][]string{}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-e" {
			k, v, _ := strings.Cut(args[i+1], "=")
			got[k] = append(got[k], v)
		}
	}
	return got
}

func TestRunArgs_プロキシの環境変数は必ず明示しEnvになければ空にする(t *testing.T) {
	req := baseRequest()
	req.Env = map[string]string{"HTTPS_PROXY": "http://moatly-egress:3128", "no_proxy": "moatly-llm", "GOOSE_PROVIDER": "ollama"}
	want := map[string]string{"HTTPS_PROXY": "http://moatly-egress:3128", "no_proxy": "moatly-llm"}
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		got := envValues(mustRunArgs(t, rt, req))
		for _, k := range proxyKeys {
			if vs := got[k]; len(vs) != 1 || vs[0] != want[k] {
				t.Errorf("%T: -e %s の値 = %q, want ちょうど1つの %q", rt, k, vs, want[k])
			}
		}
	}
}

func TestRunArgs_エージェントのコンテナはinitで起動する(t *testing.T) {
	for _, rt := range []Runtime{Podman{}, Docker{}} {
		args := mustRunArgs(t, rt, baseRequest())
		if !slices.Contains(args, "--init") {
			t.Errorf("%T: args = %q, want --init", rt, args)
		}
	}
}

func TestBuildArgs_BuildArgsはbuild_argで名前の順に足す(t *testing.T) {
	args, err := (Podman{}).BuildArgs(BuildRequest{Tag: "localhost/moatly-agent:abc", File: "/tmp/ctx/Containerfile", Context: "/tmp/ctx",
		BuildArgs: map[string]string{"BASE": "localhost/moatly-agent", "A": "1"}})
	if err != nil {
		t.Fatalf("BuildArgs() error = %v", err)
	}
	want := "build -t localhost/moatly-agent:abc --build-arg A=1 --build-arg BASE=localhost/moatly-agent -f /tmp/ctx/Containerfile /tmp/ctx"
	if got := strings.Join(args, " "); got != want {
		t.Errorf("args = %q, want %q", got, want)
	}
}

func TestBuildArgs_BuildArgsの名前が不正ならエラーになる(t *testing.T) {
	for _, k := range []string{"", "A=B", "-x", "A B"} {
		req := BuildRequest{Tag: "localhost/a", File: "/c/Containerfile", Context: "/c", BuildArgs: map[string]string{k: "v"}}
		if args, err := (Podman{}).BuildArgs(req); err == nil {
			t.Errorf("BuildArgs(%q) = %q, want エラー", k, args)
		}
	}
}

func TestRunArgs_Userを指定するとuserで渡しイメージより前に出る(t *testing.T) {
	req := baseRequest()
	req.User = "1000:1000"
	args, err := (Podman{}).RunArgs(req)
	if err != nil {
		t.Fatalf("RunArgs() error = %v", err)
	}
	i, img := slices.Index(args, "--user"), slices.Index(args, req.Image)
	if i < 0 || args[i+1] != "1000:1000" || i > img {
		t.Errorf("args = %q, want --user 1000:1000 before the image", args)
	}
}

func TestRunArgs_Userがuidとgidの数字の形でなければエラーになる(t *testing.T) {
	for _, u := range []string{"root", "0:0x", "-1", "1000:", "1000 --privileged", "agent"} {
		req := baseRequest()
		req.User = u
		if args, err := (Podman{}).RunArgs(req); err == nil {
			t.Errorf("RunArgs(User=%q) = %q, want エラー", u, args)
		}
	}
}

func TestRunArgs_Labelsを渡しキーが不正ならエラー(t *testing.T) {
	req := baseRequest()
	req.Labels = map[string]string{"moatly.lease": "123-abcd"}
	args, err := Podman{}.RunArgs(req)
	if err != nil || !slices.Contains(args, "moatly.lease=123-abcd") || args[slices.Index(args, "moatly.lease=123-abcd")-1] != "--label" {
		t.Errorf("RunArgs() = %q, %v, want --label moatly.lease=123-abcd", args, err)
	}
	req.Labels = map[string]string{"bad key": "x"}
	if _, err := (Podman{}).RunArgs(req); err == nil {
		t.Errorf("不正なキーでエラーにならない")
	}
}

func TestNetworkCreateArgs_Dockerはゲートウェイをisolatedにしてブリッジにホストのアドレスを付けない(t *testing.T) {
	args, err := (Docker{}).NetworkCreateArgs(sandbox.NetworkInternal)
	if err != nil {
		t.Fatalf("NetworkCreateArgs() error = %v", err)
	}
	for _, want := range []string{"com.docker.network.bridge.gateway_mode_ipv4=isolated", "com.docker.network.bridge.gateway_mode_ipv6=isolated"} {
		if !hasPair(args, "-o", want) {
			t.Errorf("args = %q, want -o %s", args, want)
		}
	}
	if !slices.Contains(args, "--internal") || args[len(args)-1] != sandbox.NetworkInternal {
		t.Errorf("args = %q, want --internal と名前", args)
	}
}

func TestRunArgs_KeepIDならPodmanはホストの利用者をUserに対応させるuserns引数を付ける(t *testing.T) {
	req := baseRequest()
	req.User = "1000:1000"
	req.KeepID = true
	if args := mustRunArgs(t, Podman{}, req); !contains(args, "--userns=keep-id:uid=1000,gid=1000") {
		t.Errorf("args = %q, want --userns=keep-id:uid=1000,gid=1000", args)
	}
}

func TestRunArgs_KeepIDのuidとgidはUserから取る(t *testing.T) {
	req := baseRequest()
	req.User = "1234:5678"
	req.KeepID = true
	if args := mustRunArgs(t, Podman{}, req); !contains(args, "--userns=keep-id:uid=1234,gid=5678") {
		t.Errorf("args = %q, want --userns=keep-id:uid=1234,gid=5678", args)
	}
}

func TestRunArgs_KeepIDでUserがuidとgidの形でなければエラー(t *testing.T) {
	for _, user := range []string{"", "1000", "agent"} {
		req := baseRequest()
		req.User = user
		req.KeepID = true
		if args, err := (Podman{}).RunArgs(req); err == nil {
			t.Errorf("User %q: RunArgs() = %q, want エラー", user, args)
		}
	}
}

func TestRunArgs_KeepIDでなければusernsは付かずDockerでKeepIDならエラー(t *testing.T) {
	req := baseRequest()
	req.User = "1000:1000"
	for _, a := range mustRunArgs(t, Podman{}, req) {
		if strings.HasPrefix(a, "--userns") {
			t.Errorf("args に %q, want --userns なし", a)
		}
	}
	req.KeepID = true
	if args, err := (Docker{}).RunArgs(req); err == nil {
		t.Errorf("Docker: RunArgs() = %q, want エラー（docker に keep-id は無い）", args)
	}
}
