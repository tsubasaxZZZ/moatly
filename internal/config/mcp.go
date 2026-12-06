package config

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
)

// MCPServer は、外の MCP のサーバー（Streamable HTTP）1 つ。エージェントからは、moatly の中継を通して届く。
type MCPServer struct {
	URL string `yaml:"url"`
}

// mcpName は、MCP の名前に使える形（エージェントの設定のキーと、案内の命令に入る）。
var mcpName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// reservedMCPNames は、MCP の名前に使えない名前（goose の組み込みの拡張 developer を上書きしないため）。
var reservedMCPNames = []string{"developer"}

// ValidateMCPName は、MCP の名前が使える形かを確かめる。
func ValidateMCPName(name string) error {
	if !mcpName.MatchString(name) {
		return fmt.Errorf("invalid MCP server name %q (use a-z, 0-9 and -, starting with a letter or digit)", name)
	}
	if slices.Contains(reservedMCPNames, name) {
		return fmt.Errorf("MCP server name %q is reserved (the agent's built-in extension); choose another name", name)
	}
	return nil
}

// validateMCP は、mcp: の項目をすべて確かめる（名前の順に、最初の誤りを返す）。
func validateMCP(servers map[string]MCPServer) error {
	names := make([]string, 0, len(servers))
	for n := range servers {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := ValidateMCPName(n); err != nil {
			return fmt.Errorf("mcp: %w", err)
		}
		if _, err := ParseMCPURL(servers[n].URL); err != nil {
			return fmt.Errorf("mcp.%s: %w", n, err)
		}
	}
	return nil
}

// ParseMCPURL は、MCP のサーバーの URL を分解する（形は llm.url と同じ）。
// このマシンの外は https だけ（トークンを平文で外に送らない）。パスが空なら / とみなす。
func ParseMCPURL(s string) (Endpoint, error) {
	ep, err := parseURL("MCP server URL", s)
	if err != nil {
		return Endpoint{}, err
	}
	if !ep.Local && ep.Scheme != "https" {
		return Endpoint{}, fmt.Errorf("MCP server URL must use https:// outside this machine: %q", s)
	}
	if ep.Path == "" {
		ep.Path = "/"
	}
	return ep, nil
}

// ResolvedMCP は、起動で使う外の MCP のサーバー 1 つ。
type ResolvedMCP struct {
	Name     string
	URL      string // 設定に書いた URL のまま（トークンはこの URL ごとに保存する）
	Endpoint Endpoint
	Profile  string // 書いてあるプロファイルの名前（設定ファイルなら空）
}

// addMCP は、設定ファイル（profile が空）かプロファイル profile の mcp: を r.MCP に足す。
// 同じ名前がもうあれば、どこで重なったかを言うエラーにする（どちらを使うかを moatly は選ばない）。
func (r *Resolved) addMCP(servers map[string]MCPServer, profile string) error {
	where := mcpPlace(profile)
	if err := validateMCP(servers); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	for name, s := range servers {
		if i := slices.IndexFunc(r.MCP, func(m ResolvedMCP) bool { return m.Name == name }); i >= 0 {
			return fmt.Errorf("MCP server %q is defined in both %s and %s; rename or remove one", name, mcpPlace(r.MCP[i].Profile), where)
		}
		ep, _ := ParseMCPURL(s.URL) // validateMCP で確かめた
		r.MCP = append(r.MCP, ResolvedMCP{Name: name, URL: s.URL, Endpoint: ep, Profile: profile})
	}
	return nil
}

// mcpPlace は、MCP を書いた場所の言い方（エラーと一覧に使う）。
func mcpPlace(profile string) string {
	if profile == "" {
		return "the settings file"
	}
	return fmt.Sprintf("profile %q", profile)
}
