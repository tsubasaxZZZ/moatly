package runtime

// テストリスト（使うコンテナランタイムを探す）
//   [x] 名前の指定がなく、PATH に podman があれば podman を使う
//   [x] 名前の指定がなく、podman がなければ docker を使う（podman → docker の順）
//   [x] podman が PATH になくても /opt/podman/bin にあれば使う（Mac の Podman の入れ方）
//   [x] 名前を指定されたらそれだけを探す（ほかに切り替えない）
//   [x] 知らない名前を指定されたらエラー
//   [x] 見つからなければ、入れ方の案内を含むエラー
//   [x] ホスト用の Finder は、実行できるファイルだけを実行できると見なす（ふつうのファイル・フォルダ・ないものは偽）
//   [x] docker が PATH になくても ~/.docker/bin にあれば使う（Docker Desktop のユーザー向けの入れ方）
//   [x] docker が PATH になくても /Applications/Docker.app/Contents/Resources/bin にあれば使う
//   [x] ホームが分からなければ ~/.docker/bin は探さない（ほかの場所は探す）
//   [x] auto の順は変わらない（podman が /opt/podman/bin にあれば、PATH の docker より podman）

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeHost は PATH と実行できるファイルを差し替える偽物。
type fakeHost struct {
	path  map[string]string // PATH で見つかる名前 → 場所
	files map[string]bool   // 実行できるファイル
	home  string            // ホーム。空なら分からない
}

func (h fakeHost) finder() Finder {
	return Finder{
		LookPath: func(name string) (string, error) {
			if p, ok := h.path[name]; ok {
				return p, nil
			}
			return "", fs.ErrNotExist
		},
		Executable: func(p string) bool { return h.files[p] },
		Home: func() (string, error) {
			if h.home == "" {
				return "", fs.ErrNotExist
			}
			return h.home, nil
		},
	}
}

func mustFind(t *testing.T, f Finder, name string) Found {
	t.Helper()
	got, err := f.Find(name)
	if err != nil {
		t.Fatalf("Find(%q) error = %v", name, err)
	}
	return got
}

func TestFind_指定がなくPATHにpodmanがあればpodmanを使う(t *testing.T) {
	h := fakeHost{path: map[string]string{"podman": "/usr/local/bin/podman", "docker": "/usr/local/bin/docker"}}
	got := mustFind(t, h.finder(), "")
	if got.Name != "podman" || got.Path != "/usr/local/bin/podman" {
		t.Errorf("Find() = %+v, want podman /usr/local/bin/podman", got)
	}
	if _, ok := got.Runtime.(Podman); !ok {
		t.Errorf("Runtime = %T, want Podman", got.Runtime)
	}
}

func TestFind_指定がなくpodmanがなければdockerを使う(t *testing.T) {
	h := fakeHost{path: map[string]string{"docker": "/usr/local/bin/docker"}}
	got := mustFind(t, h.finder(), "")
	if got.Name != "docker" || got.Path != "/usr/local/bin/docker" {
		t.Errorf("Find() = %+v, want docker /usr/local/bin/docker", got)
	}
	if _, ok := got.Runtime.(Docker); !ok {
		t.Errorf("Runtime = %T, want Docker", got.Runtime)
	}
}

func TestFind_podmanがPATHになくてもoptpodmanbinにあれば使う(t *testing.T) {
	h := fakeHost{
		path:  map[string]string{"docker": "/usr/local/bin/docker"},
		files: map[string]bool{"/opt/podman/bin/podman": true},
	}
	got := mustFind(t, h.finder(), "")
	if got.Name != "podman" || got.Path != "/opt/podman/bin/podman" {
		t.Errorf("Find() = %+v, want podman /opt/podman/bin/podman", got)
	}
}

func TestFind_名前を指定されたらそれだけを探す(t *testing.T) {
	h := fakeHost{path: map[string]string{"podman": "/usr/local/bin/podman", "docker": "/usr/local/bin/docker"}}
	if got := mustFind(t, h.finder(), "docker"); got.Name != "docker" {
		t.Errorf("Find(docker) = %+v, want docker", got)
	}
	h = fakeHost{path: map[string]string{"podman": "/usr/local/bin/podman"}}
	if got, err := h.finder().Find("docker"); err == nil {
		t.Errorf("Find(docker) = %+v, want エラー（指定がないものに切り替えない）", got)
	}
}

func TestFind_知らない名前を指定されたらエラーになる(t *testing.T) {
	h := fakeHost{path: map[string]string{"podman": "/usr/local/bin/podman", "nerdctl": "/usr/local/bin/nerdctl"}}
	got, err := h.finder().Find("nerdctl")
	if !errors.Is(err, ErrUnknownRuntime) {
		t.Errorf("Find(nerdctl) = %+v, %v, want ErrUnknownRuntime", got, err)
	}
}

func TestFind_見つからなければ入れ方の案内を含むエラーになる(t *testing.T) {
	for _, name := range []string{"", "podman", "docker"} {
		t.Run(name, func(t *testing.T) {
			_, err := fakeHost{}.finder().Find(name)
			if !errors.Is(err, ErrRuntimeNotFound) {
				t.Fatalf("Find(%q) error = %v, want ErrRuntimeNotFound", name, err)
			}
			if !strings.Contains(err.Error(), "https://podman.io") {
				t.Errorf("error = %q, want 入れ方の案内（https://podman.io）", err)
			}
		})
	}
}

func TestHostFinder_実行できるファイルだけを実行できると見なす(t *testing.T) {
	dir := t.TempDir()
	exe, plain := filepath.Join(dir, "podman"), filepath.Join(dir, "plain")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plain, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f := HostFinder()
	for p, want := range map[string]bool{exe: true, plain: false, dir: false, filepath.Join(dir, "none"): false} {
		if got := f.Executable(p); got != want {
			t.Errorf("Executable(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestFind_dockerがPATHになくてもホームのdockerbinにあれば使う(t *testing.T) {
	h := fakeHost{home: "/Users/u", files: map[string]bool{"/Users/u/.docker/bin/docker": true}}
	got := mustFind(t, h.finder(), "docker")
	if got.Name != "docker" || got.Path != "/Users/u/.docker/bin/docker" {
		t.Errorf("Find(docker) = %+v, want docker /Users/u/.docker/bin/docker", got)
	}
	if _, ok := got.Runtime.(Docker); !ok {
		t.Errorf("Runtime = %T, want Docker", got.Runtime)
	}
}

func TestFind_dockerがPATHになくてもDockerappの中にあれば使う(t *testing.T) {
	const app = "/Applications/Docker.app/Contents/Resources/bin/docker"
	h := fakeHost{home: "/Users/u", files: map[string]bool{app: true}}
	if got := mustFind(t, h.finder(), ""); got.Name != "docker" || got.Path != app {
		t.Errorf("Find() = %+v, want docker %s", got, app)
	}
}

func TestFind_ホームが分からなければホームの下は探さずほかの場所は探す(t *testing.T) {
	const app = "/Applications/Docker.app/Contents/Resources/bin/docker"
	h := fakeHost{files: map[string]bool{"/.docker/bin/docker": true, ".docker/bin/docker": true, app: true}}
	if got := mustFind(t, h.finder(), "docker"); got.Path != app {
		t.Errorf("Find(docker) = %+v, want %s（ホームが分からないときは ~ を探さない）", got, app)
	}
}

func TestFind_自動の順は変わらずoptpodmanbinのpodmanがPATHのdockerより先(t *testing.T) {
	h := fakeHost{
		home:  "/Users/u",
		path:  map[string]string{"docker": "/usr/local/bin/docker"},
		files: map[string]bool{"/opt/podman/bin/podman": true, "/Users/u/.docker/bin/docker": true},
	}
	if got := mustFind(t, h.finder(), ""); got.Name != "podman" {
		t.Errorf("Find() = %+v, want podman", got)
	}
}
