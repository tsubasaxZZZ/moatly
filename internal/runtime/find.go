package runtime

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strings"
)

// ErrUnknownRuntime は、知らないランタイムの名前を指定されたときのエラー。
var ErrUnknownRuntime = errors.New("unknown container runtime")

// ErrRuntimeNotFound は、ランタイムが見つからないときのエラー。
var ErrRuntimeNotFound = errors.New("container runtime not found")

// installHint は、ランタイムが見つからないときの入れ方の案内。
const installHint = "install Podman (https://podman.io/docs/installation, e.g. `brew install podman`) or Docker (https://docs.docker.com/get-docker/)"

// Finder は、使うコンテナランタイムを探す。PATH やファイルの確かめ方は差し替えられる。
type Finder struct {
	LookPath   func(name string) (string, error) // PATH から探す（exec.LookPath）
	Executable func(path string) bool            // そのファイルが実行できるか
	Home       func() (string, error)            // ホーム（~ で始まる探す場所に使う）
}

// HostFinder は、このマシンの PATH とファイルを見る Finder。
func HostFinder() Finder {
	return Finder{LookPath: exec.LookPath, Executable: executable, Home: os.UserHomeDir}
}

// executable は、p がふつうのファイルで、実行できるか。
func executable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

// Found は見つかったランタイム。
type Found struct {
	Name    string  // podman・docker
	Path    string  // 実行ファイルの場所
	Runtime Runtime // 引数を組み立てる部品
}

// candidate は、探すランタイムの1つ。
type candidate struct {
	name    string
	dirs    []string // PATH になくても探す場所
	runtime Runtime
}

// candidates は、名前の指定がないときに探す順。
var candidates = []candidate{
	// Mac の Podman（公式のインストーラー）は /opt/podman/bin に入り、PATH にないことがある
	{name: "podman", dirs: []string{"/opt/podman/bin"}, runtime: Podman{}},
	// Docker Desktop（Mac）は CLI を ~/.docker/bin（ユーザー向けの入れ方）か、アプリの中に置き、PATH にないことがある
	{name: "docker", dirs: []string{"~/.docker/bin", "/Applications/Docker.app/Contents/Resources/bin"}, runtime: Docker{}},
}

// Find はランタイムを探す。
func (f Finder) Find(name string) (Found, error) {
	if name != "" && !known(name) {
		return Found{}, fmt.Errorf("%w: %q (use podman or docker)", ErrUnknownRuntime, name)
	}
	for _, c := range candidates {
		if name != "" && c.name != name {
			continue
		}
		if got, ok := f.find(c); ok {
			return got, nil
		}
	}
	looked := "podman or docker"
	if name != "" {
		looked = name
	}
	return Found{}, fmt.Errorf("%w: %s; %s", ErrRuntimeNotFound, looked, installHint)
}

// find は、PATH、次に c.dirs の順に c を探す。
func (f Finder) find(c candidate) (Found, bool) {
	if p, err := f.LookPath(c.name); err == nil {
		return Found{Name: c.name, Path: p, Runtime: c.runtime}, true
	}
	for _, d := range c.dirs {
		d, ok := f.expand(d)
		if !ok {
			continue
		}
		if p := path.Join(d, c.name); f.Executable(p) {
			return Found{Name: c.name, Path: p, Runtime: c.runtime}, true
		}
	}
	return Found{}, false
}

func known(name string) bool {
	for _, c := range candidates {
		if c.name == name {
			return true
		}
	}
	return false
}

// expand は、~/ で始まる場所をホームの下にする。ホームが分からなければ偽。
func (f Finder) expand(dir string) (string, bool) {
	rest, ok := strings.CutPrefix(dir, "~/")
	if !ok {
		return dir, true
	}
	if f.Home == nil {
		return "", false
	}
	home, err := f.Home()
	if err != nil || !path.IsAbs(home) {
		return "", false
	}
	return path.Join(home, rest), true
}
