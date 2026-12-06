package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/runtime"
)

// ToolsContainerfile は、プロファイルの packages と tools を土台のイメージ（ARG BASE）に重ねる Containerfile。
// ダウンロードはビルドのとき（柵の外）だけ。動いているエージェントは外に出ないまま。
func ToolsContainerfile(packages []string, tools []config.Tool) string {
	var b strings.Builder
	// 入れるのは root で、終わったら土台と同じ agent に戻す（起動のときも --user で agent にする）
	b.WriteString("ARG BASE\nFROM ${BASE}\nUSER root\n")
	if len(packages) > 0 {
		b.WriteString("RUN dnf install -y --setopt=install_weak_deps=False " + strings.Join(packages, " ") + " && dnf clean all\n")
	}
	if len(tools) > 0 {
		b.WriteString("ARG TARGETARCH\n")
	}
	for _, t := range tools {
		b.WriteString(toolRun(t))
	}
	b.WriteString("USER agent\n")
	return b.String()
}

// tarFlag は、アーカイブの圧縮の種類に合う tar の指定。
var tarFlag = map[string]string{"gz": "z", "bz2": "j", "xz": "J"}

// toolRun は、1 つのツールを入れる RUN。作るイメージのアーキテクチャのダウンロードを選び、
// SHA256 を照合してから /usr/local/bin/<name> に置く。値は config で形を確かめてある（引用符や空白を含まない）。
func toolRun(t config.Tool) string {
	var b strings.Builder
	// TARGETARCH は Podman（buildah）と Docker の BuildKit が入れる。古いビルダーでは空なので uname -m で補う
	b.WriteString("RUN set -eu; arch=\"${TARGETARCH:-$(uname -m)}\"; \\\n" +
		"    case \"$arch\" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac; \\\n" +
		"    case \"$arch\" in \\\n")
	for _, a := range []struct {
		name string
		d    *config.Download
	}{{"amd64", t.AMD64}, {"arm64", t.ARM64}} {
		if a.d == nil {
			continue
		}
		fmt.Fprintf(&b, "      %s) url='%s'; sha=%s", a.name, a.d.URL, a.d.SHA256)
		if t.Bin != "" {
			fmt.Fprintf(&b, "; x=%s", tarFlag[a.d.Archive()])
		}
		b.WriteString(" ;; \\\n")
	}
	fmt.Fprintf(&b, "      *) echo \"moatly: tool %s has no download for $arch (add it to the profile)\" >&2; exit 1 ;; \\\n", t.Name)
	b.WriteString("    esac; \\\n" +
		"    d=\"$(mktemp -d)\"; \\\n" +
		"    curl -sSLf -o \"$d/dl\" \"$url\"; \\\n" +
		"    echo \"$sha  $d/dl\" | sha256sum -c -; \\\n")
	src := "dl" // 単体のバイナリはダウンロードしたものをそのまま置く
	if t.Bin != "" {
		// config で、アーカイブなら bin があり、bin があればどのアーキテクチャもアーカイブだと確かめてある
		fmt.Fprintf(&b, "    tar -x\"$x\"f \"$d/dl\" -C \"$d\" '%s'; \\\n", t.Bin)
		src = t.Bin
	}
	fmt.Fprintf(&b, "    install -m 755 \"$d/%s\" /usr/local/bin/%s; \\\n", src, t.Name)
	b.WriteString("    rm -rf \"$d\"\n")
	return b.String()
}

// ProfileLayers は、有効なプロファイルから土台のイメージに重ねるもの。
type ProfileLayers struct {
	Packages       []string
	Tools          []config.Tool
	Containerfiles []Containerfile // プロファイルの順
	Profiles       []string        // 有効なプロファイルの名前（イメージのラベルに付けて表示に使うだけ。ハッシュには入れない）
}

// Containerfile は、プロファイルの containerfile の場所と中身。
type Containerfile struct {
	Path string
	Data []byte
}

// Hash は、土台のイメージのハッシュと重ねるものから作ったハッシュ。イメージのタグとラベルに使う。
// packages と tools は、それを入れる Containerfile（config で正規化済み）の形で入れる。
func (l ProfileLayers) Hash(baseHash string) string {
	h := sha256.New()
	parts := []string{baseHash, ToolsContainerfile(l.Packages, l.Tools)}
	for _, c := range l.Containerfiles {
		parts = append(parts, c.Path, string(c.Data))
	}
	for _, p := range parts {
		// 長さを書いてから中身を書く（区切りがあいまいにならないように）
		fmt.Fprintf(h, "%d\x00%s\x00", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// ProfileImage は、土台のイメージ（AgentImage、ハッシュは baseHash）に l を重ねたイメージを用意し、その名前を返す。
// 重ねる順: packages と tools の層 → 各プロファイルの containerfile（プロファイルの順）。
// 段ごとに、直前のイメージを BASE に渡して作る。最後のイメージだけにハッシュのタグとラベルを付ける。
func (e Ensurer) ProfileImage(l ProfileLayers, baseHash string) (string, error) {
	if len(l.Packages) == 0 && len(l.Tools) == 0 && len(l.Containerfiles) == 0 {
		return AgentImage, nil
	}
	hash := l.Hash(baseHash)
	tag := AgentImage + ":" + hash
	if out, err := e.Eng.Output(e.RT.ImageLabelArgs(tag, HashLabel)...); err == nil && strings.TrimSpace(out) == hash {
		return tag, nil
	}
	type step struct {
		data    []byte
		context string // 空なら一時のフォルダ
	}
	var steps []step
	if len(l.Packages) > 0 || len(l.Tools) > 0 {
		steps = append(steps, step{data: []byte(ToolsContainerfile(l.Packages, l.Tools))})
	}
	for _, c := range l.Containerfiles {
		if !startsFromBase(c.Data) {
			return "", fmt.Errorf("%s must start with these two lines (moatly passes the image to build on as BASE):\nARG BASE\nFROM ${BASE}", c.Path)
		}
		steps = append(steps, step{data: c.Data, context: filepath.Dir(c.Path)})
	}
	tmp, err := os.MkdirTemp("", "moatly-build-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if e.Stderr != nil {
		fmt.Fprintf(e.Stderr, "Building image %s with the tools from your profiles (downloads happen only now, outside the sandbox)…\n", tag)
	}
	base := AgentImage
	for i, s := range steps {
		// 読んだ中身（ハッシュに入れたもの）を一時のファイルに書いて使う
		file := filepath.Join(tmp, fmt.Sprintf("Containerfile.%d", i+1))
		if err := os.WriteFile(file, s.data, 0o644); err != nil {
			return "", err
		}
		req := runtime.BuildRequest{Tag: fmt.Sprintf("%s-%d", tag, i+1), File: file, Context: s.context, BuildArgs: map[string]string{"BASE": base}}
		if req.Context == "" {
			req.Context = tmp
		}
		if i == len(steps)-1 {
			req.Tag, req.Labels = tag, map[string]string{HashLabel: hash}
			if len(l.Profiles) > 0 {
				req.Labels[ProfilesLabel] = strings.Join(l.Profiles, ",") // moatly down の表示だけに使う
			}
		}
		args, err := e.RT.BuildArgs(req)
		if err != nil {
			return "", err
		}
		if err := e.Eng.Run(args...); err != nil {
			return "", fmt.Errorf("build image %s: %w", tag, err)
		}
		base = req.Tag
	}
	for i := 1; i < len(steps); i++ {
		// 途中のイメージは最後のイメージの親として残る。タグだけを外す（失敗しても使うのに困らない）
		_, _ = e.Eng.Output("image", "rm", fmt.Sprintf("%s-%d", tag, i))
	}
	return tag, nil
}

// startsFromBase は、Containerfile が（空行と # の行を除いて）ARG BASE と FROM ${BASE} で始まるか。
func startsFromBase(data []byte) bool {
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if lines = append(lines, strings.Join(strings.Fields(line), " ")); len(lines) == 2 {
			break
		}
	}
	return len(lines) == 2 && lines[0] == "ARG BASE" && (lines[1] == "FROM ${BASE}" || lines[1] == "FROM $BASE")
}

// ProfileLayersFor は、有効なプロファイルから重ねるものを集め、containerfile の中身を読む。
func ProfileLayersFor(r config.Resolved) (ProfileLayers, error) {
	l := ProfileLayers{Packages: r.Packages, Tools: r.Tools, Profiles: r.Profiles}
	for _, p := range r.Containerfiles {
		data, err := os.ReadFile(p)
		if err != nil {
			return ProfileLayers{}, fmt.Errorf("read the containerfile of a profile: %w", err)
		}
		l.Containerfiles = append(l.Containerfiles, Containerfile{Path: p, Data: data})
	}
	return l, nil
}
