// Package runtime は、柵の中で起動する要求を、コンテナランタイム（Podman・Docker）の命令の引数に直す。
// ここではコンテナを起動しない。引数を組み立てるだけ。
package runtime

import (
	"fmt"
	"strings"

	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// RunRequest は、起動のたびに決まる値を含めた起動の要求。
type RunRequest struct {
	Spec    sandbox.Spec      // マウント・ネットワーク・権限
	Name    string            // コンテナ名
	Image   string            // イメージ
	Command []string          // コンテナの中で実行する命令
	Env     map[string]string // 定義から作った値だけ。ホストの環境変数は渡さない
	TTY     bool              // 端末をつなぐ
	User    string            // コンテナの中のユーザー（uid:gid）。空ならイメージの USER
	Labels  map[string]string // コンテナに付けるラベル（キーは moatly. で始まる）
	// KeepID は、ホストの利用者をコンテナの中の User（uid:gid）に対応させるか（rootless の Podman 用）。
	// rootless では、そうしないと中の User がホストの別の uid（subuid）になり、マウントしたフォルダに書けない
	KeepID bool
}

// BuildRequest は、イメージを作る要求。
type BuildRequest struct {
	Tag       string            // 作るイメージの名前
	File      string            // Containerfile（Dockerfile）の場所
	Context   string            // ビルドのコンテキストのフォルダ
	BuildArgs map[string]string // --build-arg で渡す値
	Labels    map[string]string // イメージに付けるラベル（キーは moatly. で始まる）
}

// Runtime は、コンテナランタイムの命令の引数を組み立てる。
type Runtime interface {
	RunArgs(req RunRequest) ([]string, error)
	BuildArgs(req BuildRequest) ([]string, error)
	NetworkCreateArgs(name string) ([]string, error)
	ServiceArgs(req ServiceRequest) ([]string, error)
	// HostName は、コンテナからホスト（LLM が動くマシン）を指す名前。
	HostName() string
	EgressNetworkCreateArgs(name string) ([]string, error)
	ImageLabelArgs(image, key string) []string
	ImageListArgs(key string) []string
	ContainerStateArgs(name, key string) []string
	NetworkInspectArgs(name string) []string
}

// Podman は podman の引数を組み立てる。
type Podman struct{}

// RunArgs は podman run の引数を返す。
func (Podman) RunArgs(req RunRequest) ([]string, error) {
	// podman は初期値でホストの http_proxy などをコンテナに渡すので止める
	extra := []string{"--http-proxy=false"}
	if req.KeepID {
		uid, gid, ok := strings.Cut(req.User, ":")
		if !ok || !userID.MatchString(req.User) {
			return nil, fmt.Errorf("%w: user %q (keep-id needs uid:gid)", ErrInvalidName, req.User)
		}
		extra = append(extra, "--userns=keep-id:uid="+uid+",gid="+gid)
	}
	return runArgs(req, true, extra...)
}

// Docker は docker の引数を組み立てる。
type Docker struct{}

// RunArgs は docker run の引数を返す。
func (Docker) RunArgs(req RunRequest) ([]string, error) {
	if req.KeepID {
		return nil, fmt.Errorf("%w: docker has no keep-id user namespace", ErrInvalidName)
	}
	return runArgs(req, false)
}

// BuildArgs は podman build の引数を返す。
func (Podman) BuildArgs(req BuildRequest) ([]string, error) { return buildArgs(req) }

// BuildArgs は docker build の引数を返す。
func (Docker) BuildArgs(req BuildRequest) ([]string, error) { return buildArgs(req) }

// NetworkCreateArgs は podman network create の引数を返す。
func (Podman) NetworkCreateArgs(name string) ([]string, error) { return networkCreateArgs(name) }

// NetworkCreateArgs は docker network create の引数を返す。
// Docker は internal でもブリッジにゲートウェイの IP を付け、コンテナからそのアドレス（や 0.0.0.0）で待ち受ける
// ホストのサービスに届く。gateway_mode を isolated（Docker 28 から）にして、ブリッジに IP を付けない。
func (Docker) NetworkCreateArgs(name string) ([]string, error) {
	args, err := networkCreateArgs(name)
	if err != nil {
		return nil, err
	}
	return append(args[:len(args)-1], "-o", dockerIsolated4, "-o", dockerIsolated6, name), nil
}

const (
	dockerIsolated4 = "com.docker.network.bridge.gateway_mode_ipv4=isolated"
	dockerIsolated6 = "com.docker.network.bridge.gateway_mode_ipv6=isolated"
)

// ServiceArgs は、出口のコンテナを常駐させる podman run の引数を返す。
func (Podman) ServiceArgs(req ServiceRequest) ([]string, error) {
	return serviceArgs(req, podmanAlias, true, "--http-proxy=false")
}

// ServiceArgs は、出口のコンテナを常駐させる docker run の引数を返す。
func (Docker) ServiceArgs(req ServiceRequest) ([]string, error) {
	if req.HostLoopback {
		return nil, fmt.Errorf("%w: docker has no per-container pasta to reach the host loopback", ErrUnsafeNetwork)
	}
	if req.HostAccess {
		// Docker Desktop は host.docker.internal を入れるが、Linux の Docker は入れないので明示する
		return serviceArgs(req, dockerAlias, false, "--add-host="+dockerHost+":host-gateway")
	}
	return serviceArgs(req, dockerAlias, false)
}

// HostName は、Podman が入れるホストへの名前。
func (Podman) HostName() string { return "host.containers.internal" }

// HostName は、Docker Desktop が入れるホストへの名前（Linux の Docker では --add-host で入れる）。
func (Docker) HostName() string { return dockerHost }

// dockerHost は Docker でのホストへの名前。
const dockerHost = "host.docker.internal"

// EgressNetworkCreateArgs は、出口のコンテナが外に出るためのネットワークを作る引数を返す。
func (Podman) EgressNetworkCreateArgs(name string) ([]string, error) { return egressNetworkArgs(name) }

// EgressNetworkCreateArgs は、出口のコンテナが外に出るためのネットワークを作る引数を返す。
func (Docker) EgressNetworkCreateArgs(name string) ([]string, error) { return egressNetworkArgs(name) }

// ImageLabelArgs は、イメージのラベルを読む引数を返す。Podman のイメージのラベルは直下の .Labels にある。
func (Podman) ImageLabelArgs(image, key string) []string {
	return []string{"image", "inspect", "--format", `{{index .Labels "` + key + `"}}`, image}
}

// ImageLabelArgs は、イメージのラベルを読む引数を返す。
func (Docker) ImageLabelArgs(image, key string) []string {
	return []string{"image", "inspect", "--format", `{{index .Config.Labels "` + key + `"}}`, image}
}

// ContainerStateArgs は、コンテナが動いているかとラベルを読む引数を返す。
func (Podman) ContainerStateArgs(name, key string) []string { return containerStateArgs(name, key) }

// ContainerStateArgs は、コンテナが動いているかとラベルを読む引数を返す。
func (Docker) ContainerStateArgs(name, key string) []string { return containerStateArgs(name, key) }

// NetworkInspectArgs は、ネットワークが internal かどうかと、サブネットを読む引数を返す。
func (Podman) NetworkInspectArgs(name string) []string {
	return []string{"network", "inspect", "--format", `{{.Internal}} {{range .Subnets}}{{.Subnet}} {{end}}`, name}
}

// NetworkInspectArgs は、ネットワークが internal かどうかと、サブネットを読む引数を返す。
// ゲートウェイが isolated でない internal のネットワーク（ホストで待ち受けるサービスに届く）は internal と読まない。
func (Docker) NetworkInspectArgs(name string) []string {
	internal := `{{if and .Internal .Options}}{{eq (index .Options "com.docker.network.bridge.gateway_mode_ipv4") "isolated"}}{{else}}false{{end}}`
	return []string{"network", "inspect", "--format", internal + ` {{range .IPAM.Config}}{{.Subnet}} {{end}}`, name}
}

func containerStateArgs(name, key string) []string {
	return []string{"container", "inspect", "--format", `{{.State.Running}} {{index .Config.Labels "` + key + `"}}`, name}
}

// ImageListArgs は、ラベル key の付いたイメージを「ID リポジトリ:タグ」の行で一覧する引数を返す。
func (Podman) ImageListArgs(key string) []string { return imageListArgs(key) }

// ImageListArgs は、ラベル key の付いたイメージを「ID リポジトリ:タグ」の行で一覧する引数を返す。
func (Docker) ImageListArgs(key string) []string { return imageListArgs(key) }

// 名前の無い中間のイメージ（ほかのイメージの親）は出ない。名前の無いイメージは <none>:<none> と出る。
func imageListArgs(key string) []string {
	return []string{"image", "ls", "--filter", "label=" + key, "--format", "{{.ID}} {{.Repository}}:{{.Tag}}"}
}
