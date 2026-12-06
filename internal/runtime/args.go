package runtime

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

var (
	// ErrInvalidName は、コンテナ名やイメージが空、または引数に見えるときのエラー。
	ErrInvalidName = errors.New("invalid container name or image")
	// ErrNoNetwork は、つなぐネットワークの指定がないときのエラー。
	// 指定しないとランタイムの初期値のネットワーク（外に出られる）で起動してしまう。
	ErrNoNetwork = errors.New("no network specified")
	// ErrUnsafeNetwork は、外に出られる・柵を壊すネットワークを指定したときのエラー。
	ErrUnsafeNetwork = errors.New("unsafe network")
	// ErrUnsafeMount は、柵を壊すマウント（/、ランタイムのソケット、/proc など）や、書き方のおかしいマウントのエラー。
	ErrUnsafeMount = errors.New("unsafe mount")
	// ErrInvalidEnv は、環境変数の名前が不正なときのエラー。
	ErrInvalidEnv = errors.New("invalid environment variable name")
	// ErrInvalidBuild は、イメージを作る要求のタグやパスがおかしいときのエラー。
	ErrInvalidBuild = errors.New("invalid build request")
)

var (
	// objectName は、コンテナ名として受け付ける形（podman・docker の決まりと同じ）。- で始まる引数に見えるものは通らない。
	objectName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	// networkName は、ネットワーク名として受け付ける形。moatly が作ったものだけを許す（許可の形）。
	// host・bridge や container:… のようなランタイムの特別な名前・書き方は、この形に当てはまらない。
	networkName = regexp.MustCompile(`^moatly-[a-z0-9-]+$`)
	// imageRef は、イメージとして受け付ける形。- で始まらず、空白や制御文字を含まない。
	imageRef = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:/@-]*$`)
	// userID は、コンテナの中のユーザーとして受け付ける形（uid か uid:gid の数字）。
	userID = regexp.MustCompile(`^[0-9]+(:[0-9]+)?$`)
	// envName は、環境変数の名前として受け付ける形。* で終わる名前は podman がホストから引き継ぐので許さない。
	envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// deniedSources は、中を見せるとホストを操作できる・秘密が読める場所。その下も含めて許さない。
var deniedSources = []string{
	"/proc", "/sys", "/dev", "/etc", "/run", "/var/run",
	"/private/etc", "/private/var/run",
	"/var/lib/containers", "/var/lib/docker",
}

// deniedTargets は、コンテナの中で上書きすると柵が崩れる場所。
var deniedTargets = []string{"/proc", "/sys", "/dev"}

// hardening は、どんな要求でも必ず付ける、柵を固める引数。Spec の値では緩められない。
// 出口のコンテナにも同じものを付ける。
var hardening = []string{
	"--cap-drop", "ALL",
	"--security-opt", "no-new-privileges",
	"--read-only",
	"--tmpfs", "/tmp",
	"--pids-limit", "512", // fork bomb で手元のマシンを止めさせない
}

// runArgs は podman・docker に共通の run の引数を組み立てる。extra はランタイムごとに足す引数。
func runArgs(req RunRequest, relabel bool, extra ...string) ([]string, error) {
	if !objectName.MatchString(req.Name) || !imageRef.MatchString(req.Image) {
		return nil, fmt.Errorf("%w: name %q, image %q", ErrInvalidName, req.Name, req.Image)
	}
	// --init: PID 1 でシグナルを中継し、ゾンビを回収する（エージェントは多くの子のプロセスを作る）
	args := append([]string{"run", "--rm", "--init"}, hardening...)
	args = append(args, extra...)

	mounts, err := mountArgs(req.Spec.Mounts, relabel)
	if err != nil {
		return nil, err
	}
	args = append(args, mounts...)

	networks, err := networkArgs(req.Spec.Networks)
	if err != nil {
		return nil, err
	}
	args = append(args, networks...)

	if req.TTY {
		args = append(args, "-it")
	}
	if req.User != "" {
		if !userID.MatchString(req.User) {
			return nil, fmt.Errorf("%w: user %q (use uid:gid)", ErrInvalidName, req.User)
		}
		args = append(args, "--user", req.User)
	}

	env, err := envArgs(req.Env)
	if err != nil {
		return nil, err
	}
	args = append(args, env...)

	labels, err := labelArgs(req.Labels)
	if err != nil {
		return nil, err
	}
	args = append(args, labels...)

	args = append(args, "--name", req.Name, req.Image)
	return append(args, req.Command...), nil
}

// relabel なら、SELinux のラベルを共有のもの（:z と同じ）に付け直す指定を足す（Podman だけ。docker の --mount は受け付けない）。
// :Z（このコンテナ専用）にしないのは、同じフォルダを同時に複数のコンテナがマウントしうるため（同じ作業フォルダの moatly を 2 つ、
// 中継のキーのファイルなど）。:Z では最後にマウントしたコンテナだけが読め、先のコンテナが読めなくなる。
func mountArgs(mounts []sandbox.Mount, relabel bool) ([]string, error) {
	var args []string
	for _, m := range mounts {
		src, dst, err := checkMount(m)
		if err != nil {
			return nil, err
		}
		opt := "type=bind,src=" + src + ",dst=" + dst
		if m.ReadOnly {
			opt += ",readonly"
		}
		if relabel {
			opt += ",relabel=shared"
		}
		args = append(args, "--mount", opt)
	}
	return args, nil
}

// checkMount は、マウントが柵を壊さないかを確かめ、整えたパスを返す。
func checkMount(m sandbox.Mount) (src, dst string, err error) {
	if !wellFormedPath(m.Source) || !wellFormedPath(m.Target) {
		return "", "", fmt.Errorf("%w: %q -> %q", ErrUnsafeMount, m.Source, m.Target)
	}
	src, dst = path.Clean(m.Source), path.Clean(m.Target)
	if dst == "/" || under(dst, deniedTargets) {
		return "", "", fmt.Errorf("%w: target %q", ErrUnsafeMount, m.Target)
	}
	if src == "/" || strings.HasSuffix(src, ".sock") || under(src, deniedSources) {
		return "", "", fmt.Errorf("%w: source %q", ErrUnsafeMount, m.Source)
	}
	return src, dst, nil
}

// wellFormedPath は、絶対パスで、--mount の区切り（,）や制御文字を含まないか。
func wellFormedPath(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.Contains(p, ",") {
		return false
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// under は、p が dirs のどれか、またはその下か。
func under(p string, dirs []string) bool {
	for _, d := range dirs {
		if p == d || strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

func networkArgs(networks []string) ([]string, error) {
	if len(networks) == 0 {
		return nil, ErrNoNetwork
	}
	var args []string
	for _, n := range networks {
		if err := checkNetworkName(n); err != nil {
			return nil, err
		}
		args = append(args, "--network", n)
	}
	return args, nil
}

// checkNetworkName は、moatly のネットワークの名前の形かを確かめる。
func checkNetworkName(n string) error {
	if !networkName.MatchString(n) {
		return fmt.Errorf("%w: %q", ErrUnsafeNetwork, n)
	}
	return nil
}

// proxyEnv は、ランタイムがホストから持ち込みうるプロキシの環境変数。
// docker は ~/.docker/config.json の proxies を、-e で指定済みでない変数にだけ入れる（docker/cli の
// ConfigFile.ParseProxyConfig）。podman は --http-proxy の初期値でホストの値を入れる。
// どちらも、ここで必ず -e で明示して塞ぐ。
var proxyEnv = []string{
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY", "FTP_PROXY",
	"http_proxy", "https_proxy", "no_proxy", "all_proxy", "ftp_proxy",
}

// envArgs は Env を -e KEY=VALUE に直す。値のない -e KEY（ホストからの引き継ぎ）は決して作らない。
// プロキシの環境変数は、Env になければ空の値で必ず出す。
func envArgs(env map[string]string) ([]string, error) {
	merged := make(map[string]string, len(env)+len(proxyEnv))
	for _, k := range proxyEnv {
		merged[k] = ""
	}
	for k, v := range env {
		if !envName.MatchString(k) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidEnv, k)
		}
		merged[k] = v
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys) // 同じ要求からは同じ引数になるように
	var args []string
	for _, k := range keys {
		args = append(args, "-e", k+"="+merged[k])
	}
	return args, nil
}

// buildArgs は podman・docker に共通の build の引数を組み立てる。
func buildArgs(req BuildRequest) ([]string, error) {
	if !imageRef.MatchString(req.Tag) || !strings.HasPrefix(req.File, "/") || !strings.HasPrefix(req.Context, "/") {
		return nil, fmt.Errorf("%w: tag %q, file %q, context %q", ErrInvalidBuild, req.Tag, req.File, req.Context)
	}
	labels, err := labelArgs(req.Labels)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidBuild, err)
	}
	args := append([]string{"build", "-t", req.Tag}, labels...)
	keys := make([]string, 0, len(req.BuildArgs))
	for k := range req.BuildArgs {
		if !envName.MatchString(k) {
			return nil, fmt.Errorf("%w: build arg %q", ErrInvalidBuild, k)
		}
		keys = append(keys, k)
	}
	sort.Strings(keys) // 同じ要求からは同じ引数になるように
	for _, k := range keys {
		args = append(args, "--build-arg", k+"="+req.BuildArgs[k])
	}
	return append(args, "-f", req.File, req.Context), nil
}

// networkCreateArgs は、外への経路がない（--internal）ネットワークを作る引数を組み立てる。
func networkCreateArgs(name string) ([]string, error) {
	if err := checkNetworkName(name); err != nil {
		return nil, err
	}
	return []string{"network", "create", "--internal", name}, nil
}

// egressNetworkArgs は、外に出られるネットワーク（出口のコンテナだけをつなぐ）を作る引数を組み立てる。
func egressNetworkArgs(name string) ([]string, error) {
	if err := checkNetworkName(name); err != nil {
		return nil, err
	}
	return []string{"network", "create", name}, nil
}
