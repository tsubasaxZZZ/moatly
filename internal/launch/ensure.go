package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsubasaxZZZ/moatly/internal/runtime"
)

// Engine は、ランタイムの命令を実行する。単体テストでは偽物に差し替える。
type Engine interface {
	// Output は命令を実行して標準出力を返す。失敗したら標準エラーを含むエラーを返す。
	Output(args ...string) (string, error)
	// Run は、出力を利用者に見せながら命令を実行する（イメージのビルドなど時間のかかるもの）。
	Run(args ...string) error
}

// Ensurer は、ネットワーク・イメージ・出口のコンテナを用意する。
type Ensurer struct {
	RT     runtime.Runtime
	Eng    Engine
	Cmd    string    // 案内に出すランタイムの命令の名前（podman・docker）
	Defs   fs.FS     // コンテナの定義（containers.FS）
	Stderr io.Writer // 利用者への案内（ビルドの前の 1 行など）。nil なら出さない
	// Alive は、リースの名前の持ち主の moatly が生きているか。nil なら置き去りを探さない
	Alive func(lease string) bool
	// Store は、自分の置き場所の識別（StoreID）。置き去りと判定するのは、これと同じ識別のエージェントだけ
	Store string
}

// Networks は、内側のネットワーク internalNet（moatly-internal-<hash>）と moatly-egress を用意し、
// internalNet のサブネットを返す。
func (e Ensurer) Networks(internalNet string) (string, error) {
	internal, subnet, err := e.network(internalNet, e.RT.NetworkCreateArgs)
	if err != nil {
		return "", err
	}
	if !internal {
		// 外への経路があるネットワークにエージェントを置くと柵が成り立たない
		return "", fmt.Errorf("network %s exists but is not internal (it can reach the outside); remove it and run moatly again: %s network rm %s",
			internalNet, e.cmd(), internalNet)
	}
	if _, _, err := e.network(NetworkEgress, e.RT.EgressNetworkCreateArgs); err != nil {
		return "", err
	}
	return subnet, nil
}

// network は、ネットワークがなければ作り、internal かどうかとサブネットを返す。
func (e Ensurer) network(name string, create func(string) ([]string, error)) (bool, string, error) {
	out, err := e.Eng.Output(e.RT.NetworkInspectArgs(name)...)
	if err != nil {
		args, err := create(name)
		if err != nil {
			return false, "", err
		}
		_, cerr := e.Eng.Output(args...)
		// 同時に起動したほかの moatly が先に作っていれば「もうある」で失敗する。あればそれを使う
		if out, err = e.Eng.Output(e.RT.NetworkInspectArgs(name)...); err != nil {
			if cerr != nil {
				return false, "", fmt.Errorf("create network %s: %w", name, cerr)
			}
			return false, "", fmt.Errorf("inspect network %s: %w", name, err)
		}
	}
	fields := strings.Fields(out)
	if len(fields) < 2 {
		return false, "", fmt.Errorf("network %s has no subnet: %q", name, out)
	}
	return fields[0] == "true", fields[1], nil
}

func (e Ensurer) cmd() string {
	if e.Cmd == "" {
		return "podman"
	}
	return e.Cmd
}

// Image は、Defs の dir の定義から tag のイメージを用意し、定義のハッシュを返す。
func (e Ensurer) Image(tag, dir string) (string, error) {
	hash, err := DefinitionHash(e.Defs, dir)
	if err != nil {
		return "", err
	}
	if out, err := e.Eng.Output(e.RT.ImageLabelArgs(tag, HashLabel)...); err == nil && strings.TrimSpace(out) == hash {
		return hash, nil
	}
	tmp, err := os.MkdirTemp("", "moatly-build-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := WriteDefinition(e.Defs, dir, tmp); err != nil {
		return "", err
	}
	args, err := e.RT.BuildArgs(runtime.BuildRequest{
		Tag:     tag,
		File:    filepath.Join(tmp, "Containerfile"),
		Context: tmp,
		Labels:  map[string]string{HashLabel: hash},
	})
	if err != nil {
		return "", err
	}
	if e.Stderr != nil {
		fmt.Fprintf(e.Stderr, "Building image %s (first run or after an update; this can take a few minutes)…\n", tag)
	}
	if err := e.Eng.Run(args...); err != nil {
		return "", fmt.Errorf("build image %s: %w", tag, err)
	}
	return hash, nil
}

// ServiceHash は、出口のコンテナの引数とイメージのハッシュから作ったハッシュ。
func (e Ensurer) ServiceHash(req runtime.ServiceRequest, imageHash string) (string, error) {
	req.Labels = nil
	args, err := e.RT.ServiceArgs(req)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, a := range append(args, imageHash) {
		fmt.Fprintf(h, "%d\x00%s\x00", len(a), a)
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// Service は出口のコンテナを用意する。同じハッシュで動いていれば何もしない。
func (e Ensurer) Service(req runtime.ServiceRequest, imageHash string) (bool, error) {
	return e.service(req, req, imageHash)
}

// service は Service と同じ。ただし、作り直すかを決めるハッシュは hashReq から作る
// （前の中継のように、作るときのネットワークが最初の組み合わせで変わるものを、それで作り直さないため）。
func (e Ensurer) service(req, hashReq runtime.ServiceRequest, imageHash string) (bool, error) {
	hash, err := e.ServiceHash(hashReq, imageHash)
	if err != nil {
		return false, err
	}
	if out, err := e.Eng.Output(e.RT.ContainerStateArgs(req.Name, HashLabel)...); err == nil && strings.TrimSpace(out) == "true "+hash {
		return false, nil
	}
	// 表示のためのラベル（ハッシュには入れない）はそのまま残し、ハッシュを足す
	labels := map[string]string{HashLabel: hash}
	for k, v := range req.Labels {
		if k != HashLabel {
			labels[k] = v
		}
	}
	req.Labels = labels
	args, err := e.RT.ServiceArgs(req)
	if err != nil {
		return false, err
	}
	_, _ = e.Eng.Output("rm", "-f", req.Name) // なければ失敗するが、それでよい
	if _, err := e.Eng.Output(args...); err != nil {
		// 同時に起動したほかの moatly が、同じものを先に作ったなら、それを使う
		if out, ierr := e.Eng.Output(e.RT.ContainerStateArgs(req.Name, HashLabel)...); ierr == nil && strings.TrimSpace(out) == "true "+hash {
			return true, nil
		}
		return false, fmt.Errorf("start %s: %w", req.Name, err)
	}
	return true, nil
}

// containerNetworksFormat は、コンテナがつながっているネットワークを空白区切りで読む書式（Podman・Docker 共通）。
const containerNetworksFormat = `{{range $k, $v := .NetworkSettings.Networks}}{{$k}} {{end}}`

// ContainerNetworks は、コンテナがつながっているネットワークの名前。
func (e Ensurer) ContainerNetworks(name string) ([]string, error) {
	out, err := e.Eng.Output("container", "inspect", "--format", containerNetworksFormat, name)
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// Connect は、コンテナ name を networks のうちまだつながっていないものに、別名 alias を付けてつなぐ。
func (e Ensurer) Connect(name, alias string, networks ...string) error {
	have, err := e.ContainerNetworks(name)
	if err != nil {
		return fmt.Errorf("inspect %s: %w", name, err)
	}
	for _, n := range networks {
		if slices.Contains(have, n) {
			continue
		}
		if _, err := e.Eng.Output("network", "connect", "--alias", alias, n, name); err != nil {
			return fmt.Errorf("connect %s to %s: %w", name, n, err)
		}
		have = append(have, n)
	}
	return nil
}
