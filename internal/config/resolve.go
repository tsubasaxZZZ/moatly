package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrRemoteNotApproved は、llm.url がこのマシンの外なのに、人がその宛先を承認していないときのエラー。
// 外に送ってよいかは、人が端末で確認して remote_approved に書く（エージェントや作業フォルダの設定では決めない）。
var ErrRemoteNotApproved = errors.New("llm.url is outside this machine and has not been approved; a person must confirm it at the terminal")

// Flags はコマンドの引数のうち、設定にかかわるもの。
type Flags struct {
	RW       bool     // --rw
	Profiles []string // -p <名前>
}

// Resolved は実際に使う設定。
type Resolved struct {
	Runtime        string // auto | podman | docker
	Agent          string
	WorkdirRW      bool     // 今いるフォルダ（/work）に書き込める
	Profiles       []string // 有効なプロファイルの名前（設定の profiles のあとに -p の分）
	Egress         []string // 柵の外へ出てよい宛先（host:443）。有効なプロファイルの分を集めたもの
	Packages       []string // エージェントのイメージに足すパッケージ（並べて重複を除いたもの）
	Tools          []Tool   // エージェントのイメージに足すバイナリ（プロファイルの順）
	Containerfiles []string // イメージに重ねる Containerfile の絶対パス（プロファイルの順）
	State          []string // ツールが書く場所（/home/agent からの相対パス。プロファイルの順で重複なし）
	LLM            LLMEndpoint
	MCP            []ResolvedMCP // 使う外の MCP（名前の順）
	OTel           *ResolvedOTel // OpenTelemetry の送り先（設定ファイルの otel:。無ければ nil）
}

// LLMEndpoint はエージェントがつなぐ LLM。宛先は承認済み（このマシンか、remote_approved と一致）。
type LLMEndpoint struct {
	Endpoint
	URL     string
	Model   string
	Context int
	// InsecureSkipVerify は、https の LLM の証明書を確かめない（llm.insecure_skip_verify）
	InsecureSkipVerify bool
	// CAFile は、https の LLM の証明書を確かめるのに足す CA の PEM のファイル（llm.ca_file。絶対パス。無ければ空）
	CAFile string
}

// Resolve は設定ファイルの中身とコマンドの引数から、実際に使う設定を決める。
func Resolve(cfg Config, flags Flags, profiles ProfileSource) (Resolved, error) {
	r := Resolved{
		Runtime:   cfg.Runtime,
		Agent:     cfg.Agent,
		WorkdirRW: flags.RW || cfg.Workdir == "rw",
	}
	ep, err := ParseLLMURL(cfg.LLM.URL)
	if err != nil {
		return Resolved{}, err
	}
	if !ep.Local && cfg.LLM.RemoteApproved != cfg.LLM.URL {
		return Resolved{}, fmt.Errorf("%w: %s", ErrRemoteNotApproved, cfg.LLM.URL)
	}
	r.LLM = LLMEndpoint{Endpoint: ep, URL: cfg.LLM.URL, Model: cfg.LLM.Model, Context: cfg.LLM.Context, InsecureSkipVerify: cfg.LLM.InsecureSkipVerify, CAFile: cfg.LLM.CAFile}
	if err := r.addMCP(cfg.MCP, ""); err != nil {
		return Resolved{}, err
	}
	r.OTel = resolveOTel(cfg.OTel)
	for _, name := range append(append([]string{}, cfg.Profiles...), flags.Profiles...) {
		if slices.Contains(r.Profiles, name) {
			continue
		}
		p, err := lookupProfile(profiles, name)
		if err != nil {
			return Resolved{}, err
		}
		r.Profiles = append(r.Profiles, name)
		for _, e := range p.Egress {
			e = strings.ToLower(e) // DNS の名前は大文字と小文字を区別しない
			if err := validateEgress(e); err != nil {
				return Resolved{}, fmt.Errorf("profile %q: %w", name, err)
			}
			if !slices.Contains(r.Egress, e) {
				r.Egress = append(r.Egress, e)
			}
		}
		if err := r.addTools(p); err != nil {
			return Resolved{}, fmt.Errorf("profile %q: %w", name, err)
		}
		if err := r.addMCP(p.MCP, name); err != nil {
			return Resolved{}, err
		}
	}
	slices.SortFunc(r.MCP, func(a, b ResolvedMCP) int { return strings.Compare(a.Name, b.Name) })
	slices.Sort(r.Packages)
	r.Packages = slices.Compact(r.Packages)
	return r, nil
}

// lookupProfile は名前でプロファイルを探す。知らない名前なら、使える名前の一覧付きのエラーにする。
func lookupProfile(src ProfileSource, name string) (Profile, error) {
	p, ok, err := src.Profile(name)
	if err != nil {
		return Profile{}, err
	}
	if ok {
		return p, nil
	}
	names, err := src.Names()
	if err != nil {
		return Profile{}, err
	}
	slices.Sort(names)
	available := strings.Join(names, ", ")
	if available == "" {
		available = "none"
	}
	err = fmt.Errorf("unknown profile %q (available: %s)", name, available)
	if l, ok := src.(profileLocator); ok {
		err = fmt.Errorf("%w. Put profiles in %s", err, l.Location())
	}
	return Profile{}, err
}

// profileLocator は、プロファイルを置く場所を案内できる ProfileSource。
type profileLocator interface {
	// Location は、プロファイルを置くファイルの場所（<name> の部分はそのまま）。
	Location() string
}

// Profile は、柵の外へ出てよい宛先などを足すためのまとまり。
type Profile struct {
	Egress        []string `yaml:"egress"`        // host:443 の形だけ
	Packages      []string `yaml:"packages"`      // ディストリのパッケージ（dnf）
	Tools         []Tool   `yaml:"tools"`         // 版を固定したバイナリ
	Containerfile string   `yaml:"containerfile"` // 逃げ道: イメージに重ねる Containerfile
	State         []string `yaml:"state"`         // ツールが書く場所（/home/agent からの相対パス）
	// MCP は、このプロファイルを有効にしたときに使う外の MCP のサーバー（名前 → URL）
	MCP map[string]MCPServer `yaml:"mcp,omitempty"`
}

// ProfileSource はプロファイルを名前で探す。
type ProfileSource interface {
	// Profile は名前でプロファイルを探す。見つからなければ ok が false。
	Profile(name string) (p Profile, ok bool, err error)
	// Names は使える名前の一覧。
	Names() ([]string, error)
}
