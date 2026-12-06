package runtime

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// ServiceRequest は、出口のコンテナ（moatly-proxy・moatly-llm）を常駐させる要求。
type ServiceRequest struct {
	Name     string
	Image    string
	Networks []string          // internal と egress の両方
	Env      map[string]string // ホストの環境変数は渡さない
	Mounts   []sandbox.Mount   // すべて読み取り専用でマウントする
	Labels   map[string]string // キーは moatly. で始まる
	// Aliases は、ネットワークごとの別名（ネットワーク → 別名）。そのネットワークの上でだけ名前で引ける
	Aliases map[string]string
	// HostAccess は、コンテナからホスト（LLM が動くマシン）に名前で届く必要があるか
	HostAccess bool
	// HostLoopback は、ホストの loopback（127.0.0.1 で待ち受ける LLM）に届くネットワークで動かすか。
	// Podman では、そのコンテナだけの pasta で動かす（Networks とは一緒に指定できない）。Docker では使えない
	HostLoopback bool
	// Volumes は、名前付きボリューム（前と後ろの中継をつなぐソケットの置き場所）
	Volumes []Volume
}

// Volume は、名前付きボリュームのマウント。Writable でなければ読み取り専用で付く。
type Volume struct {
	Name     string
	Target   string
	Writable bool
}

// labelKey は、付けてよいラベルのキーの形。
var labelKey = regexp.MustCompile(`^moatly\.[a-z0-9][a-z0-9_.-]*$`)

func serviceArgs(req ServiceRequest, alias aliasFormat, relabel bool, extra ...string) ([]string, error) {
	if !objectName.MatchString(req.Name) || !imageRef.MatchString(req.Image) {
		return nil, fmt.Errorf("%w: name %q, image %q", ErrInvalidName, req.Name, req.Image)
	}
	args := []string{"run", "-d", "--restart", "unless-stopped"}
	args = append(args, hardening...)
	args = append(args, extra...)

	mounts := make([]sandbox.Mount, len(req.Mounts))
	for i, m := range req.Mounts {
		m.ReadOnly = true
		mounts[i] = m
	}
	margs, err := mountArgs(mounts, relabel)
	if err != nil {
		return nil, err
	}
	args = append(args, margs...)
	vargs, err := volumeArgs(req.Volumes)
	if err != nil {
		return nil, err
	}
	args = append(args, vargs...)

	networks, err := serviceNetworkArgs(req.Networks, req.Aliases, alias)
	if req.HostLoopback {
		networks, err = hostLoopbackArgs(req)
	}
	if err != nil {
		return nil, err
	}
	args = append(args, networks...)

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
	return append(args, "--name", req.Name, req.Image), nil
}

// labelArgs はラベルを --label k=v に直す（キーの順に並べる）。
func labelArgs(labels map[string]string) ([]string, error) {
	keys := make([]string, 0, len(labels))
	for k, v := range labels {
		if !labelKey.MatchString(k) || strings.ContainsAny(v, "\n\r") {
			return nil, fmt.Errorf("invalid label %q", k)
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var args []string
	for _, k := range keys {
		args = append(args, "--label", k+"="+labels[k])
	}
	return args, nil
}

// aliasFormat は、別名付きでネットワークにつなぐ --network の値の書き方（ランタイムごとに違う）。
type aliasFormat func(network, alias string) string

func podmanAlias(network, alias string) string { return network + ":alias=" + alias }
func dockerAlias(network, alias string) string { return "name=" + network + ",alias=" + alias }

// serviceNetworkArgs は、ネットワークの --network を作る。別名はそのネットワークの上だけに付ける。
func serviceNetworkArgs(networks []string, aliases map[string]string, format aliasFormat) ([]string, error) {
	for n, a := range aliases {
		if !slices.Contains(networks, n) {
			return nil, fmt.Errorf("%w: alias for %q, which is not connected", ErrUnsafeNetwork, n)
		}
		if !objectName.MatchString(a) {
			return nil, fmt.Errorf("%w: alias %q", ErrInvalidName, a)
		}
	}
	args, err := networkArgs(networks)
	if err != nil {
		return nil, err
	}
	for i := 1; i < len(args); i += 2 {
		if a, ok := aliases[args[i]]; ok {
			args[i] = format(args[i], a)
		}
	}
	return args, nil
}

// volumeArgs は、名前付きボリュームを --mount type=volume に直す。Writable でなければ readonly を付ける。
// 名前付きボリュームはランタイムが container_file_t でラベルを付けるので、relabel は付けない。
func volumeArgs(volumes []Volume) ([]string, error) {
	var args []string
	for _, v := range volumes {
		if !objectName.MatchString(v.Name) || !wellFormedPath(v.Target) {
			return nil, fmt.Errorf("%w: volume %q -> %q", ErrUnsafeMount, v.Name, v.Target)
		}
		opt := "type=volume,src=" + v.Name + ",dst=" + v.Target
		if !v.Writable {
			opt += ",readonly"
		}
		args = append(args, "--mount", opt)
	}
	return args, nil
}

// hostLoopbackNetwork は、そのコンテナだけの pasta で、169.254.1.2 をホストの loopback に向ける指定（rootless の Podman）。
// Podman は host.containers.internal を 169.254.1.2 にするので、中継の宛先（RelayFor の hostName）は変わらない。
// 利用者ごとの rootless-netns（ブリッジのネットワークが通るもの）には触らないので、ほかのコンテナには効かない。
const hostLoopbackNetwork = "pasta:--map-host-loopback,169.254.1.2"

// hostLoopbackArgs は、ホストの loopback に届くネットワークの引数。ほかのネットワーク・別名とは一緒に指定できない。
func hostLoopbackArgs(req ServiceRequest) ([]string, error) {
	if len(req.Networks) > 0 || len(req.Aliases) > 0 {
		return nil, fmt.Errorf("%w: host loopback cannot be combined with networks %q", ErrUnsafeNetwork, req.Networks)
	}
	return []string{"--network", hostLoopbackNetwork}, nil
}
