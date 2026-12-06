package config

import (
	"fmt"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// packageName は、パッケージの名前として受け付ける形。dnf のオプションや空白を混ぜさせない。
var packageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// toolName は、ツールの名前（/usr/local/bin/<name> に置く）として受け付ける形。
var toolName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// binPath は、アーカイブの中のパスとして受け付ける形（相対パス。区切りは - で始まらない）。
var binPath = regexp.MustCompile(`^[A-Za-z0-9._+][A-Za-z0-9._+-]*(/[A-Za-z0-9._+][A-Za-z0-9._+-]*)*$`)

// sha256Hex は、SHA256 の 16 進（小文字に揃えたあと）。
var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// toolURL は、ダウンロード先として受け付ける形。https だけで、ホストが要る。
// ビルドのシェルに渡すので、空白・引用符・$ などシェルで意味を持つ文字は受け付けない。
var toolURL = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(:[0-9]+)?(/[A-Za-z0-9._~/%+=&?:@,;!*-]*)?$`)

// Tool は、ビルドのときにダウンロードしてエージェントのイメージに入れる、版を固定したバイナリ。
type Tool struct {
	Name  string    `yaml:"name"`
	Bin   string    `yaml:"bin"`   // アーカイブの中のパス。単体のバイナリなら空
	AMD64 *Download `yaml:"amd64"` // アーキテクチャごとのダウンロード
	ARM64 *Download `yaml:"arm64"`
}

// Download は、1 つのアーキテクチャのダウンロード先と、その中身の SHA256。
type Download struct {
	URL    string `yaml:"url"`
	SHA256 string `yaml:"sha256"`
}

// addTools は、プロファイルの packages・tools・containerfile を確かめて r に足す。
func (r *Resolved) addTools(p Profile) error {
	for _, pkg := range p.Packages {
		if !packageName.MatchString(pkg) {
			return fmt.Errorf("invalid package name %q", pkg)
		}
	}
	for _, t := range p.Tools {
		t, err := t.normalized()
		if err != nil {
			return err
		}
		i := slices.IndexFunc(r.Tools, func(o Tool) bool { return o.Name == t.Name })
		if i < 0 {
			r.Tools = append(r.Tools, t)
			continue
		}
		if !reflect.DeepEqual(r.Tools[i], t) {
			// どちらを入れるかを黙って決めない
			return fmt.Errorf("tool %q is also in an earlier profile with a different download; keep only one", t.Name)
		}
	}
	r.Packages = append(r.Packages, p.Packages...)
	for _, st := range p.State {
		if !binPath.MatchString(st) || path.Clean(st) != st || st == "." || slices.Contains(strings.Split(st, "/"), "..") {
			return fmt.Errorf("state must be a clean path relative to /home/agent, without . or ..: %q", st)
		}
		if slices.Contains(r.State, st) {
			continue
		}
		for _, o := range r.State {
			if strings.HasPrefix(st, o+"/") || strings.HasPrefix(o, st+"/") {
				// 親の state に書けるエージェントが、子のマウントの元をリンクに置き換えられてしまう
				return fmt.Errorf("state %q is inside or contains state %q of an enabled profile; use paths that do not nest", st, o)
			}
		}
		r.State = append(r.State, st)
	}
	if p.Containerfile != "" {
		if !filepath.IsAbs(p.Containerfile) {
			return fmt.Errorf("containerfile must be an absolute path or relative to the profile folder: %q", p.Containerfile)
		}
		r.Containerfiles = append(r.Containerfiles, p.Containerfile)
	}
	return nil
}

// normalized は、ツールの書き方を確かめ、sha256 を小文字に揃えた写しを返す（元のプロファイルは変えない）。
func (t Tool) normalized() (Tool, error) {
	if !toolName.MatchString(t.Name) {
		return Tool{}, fmt.Errorf("invalid tool name %q (use a-z, 0-9, ., _ and -)", t.Name)
	}
	if t.Bin != "" && (!binPath.MatchString(t.Bin) || slices.Contains(strings.Split(t.Bin, "/"), "..")) {
		return Tool{}, fmt.Errorf("tool %q: bin must be a relative path inside the archive without ..: %q", t.Name, t.Bin)
	}
	if t.AMD64 == nil && t.ARM64 == nil {
		return Tool{}, fmt.Errorf("tool %q: write a download for amd64 or arm64 (or both)", t.Name)
	}
	for _, d := range []**Download{&t.AMD64, &t.ARM64} {
		if *d == nil {
			continue
		}
		c := **d
		if !toolURL.MatchString(c.URL) {
			return Tool{}, fmt.Errorf("tool %q: url must be https:// without spaces or quotes: %q", t.Name, c.URL)
		}
		c.SHA256 = strings.ToLower(c.SHA256)
		if !sha256Hex.MatchString(c.SHA256) {
			return Tool{}, fmt.Errorf("tool %q: sha256 must be 64 hexadecimal digits: %q", t.Name, c.SHA256)
		}
		if archive := c.Archive() != ""; archive && t.Bin == "" {
			return Tool{}, fmt.Errorf("tool %q: %s is an archive; write bin (the path of the binary inside it)", t.Name, c.URL)
		} else if !archive && t.Bin != "" {
			return Tool{}, fmt.Errorf("tool %q: %s is a single binary (not .tar.gz, .tgz, .tar.bz2 or .tar.xz); remove bin", t.Name, c.URL)
		}
		*d = &c
	}
	return t, nil
}

// Archive は、URL の末尾から見分けたアーカイブの圧縮の種類（gz・bz2・xz）。アーカイブでなければ空（単体のバイナリ）。
func (d Download) Archive() string {
	u, _, _ := strings.Cut(d.URL, "?")
	u, _, _ = strings.Cut(u, "#")
	for _, a := range []struct{ suffix, kind string }{
		{".tar.gz", "gz"}, {".tgz", "gz"}, {".tar.bz2", "bz2"}, {".tar.xz", "xz"},
	} {
		if strings.HasSuffix(u, a.suffix) {
			return a.kind
		}
	}
	return ""
}
