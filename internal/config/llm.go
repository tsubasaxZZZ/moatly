package config

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Endpoint は llm.url を分解したもの。
type Endpoint struct {
	Scheme string // http か https
	Host   string
	Port   int
	Path   string // 例 /v1
	Local  bool   // このマシン（localhost / 127.0.0.1 / ::1）
}

// ParseLLMURL は llm.url を分解する。
// ユーザー名・クエリ・# は受け付けない（秘密を URL に書かせない・宛先をあいまいにしない）。
func ParseLLMURL(s string) (Endpoint, error) {
	return parseURL("llm.url", s)
}

// parseURL は、設定の field に書いた URL（LLM・MCP）を分解する。
// ユーザー名・クエリ・# は受け付けない（秘密を URL に書かせない・宛先をあいまいにしない）。
func parseURL(field, s string) (Endpoint, error) {
	u, err := url.Parse(s)
	if err != nil {
		return Endpoint{}, fmt.Errorf("%s: %w", field, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return Endpoint{}, fmt.Errorf("%s must start with http:// or https://: %q", field, s)
	}
	if u.User != nil || strings.ContainsAny(s, "?#") {
		return Endpoint{}, fmt.Errorf("%s must not contain a user name, query or fragment: %q", field, s)
	}
	if u.Hostname() == "" {
		return Endpoint{}, fmt.Errorf("%s has no host: %q", field, s)
	}
	if !validHost(u.Hostname()) {
		return Endpoint{}, fmt.Errorf("%s has an invalid host (use a DNS name or an IP address): %q", field, s)
	}
	if !llmPath.MatchString(u.EscapedPath()) {
		// パスは中継の環境変数（LLM_PREFIX・MCP_PATH）に入り、中継が上流に送るパスになる。
		// 予想できる形に限り、区切り（; { }）・変数（$）・空白・% による符号化を入れさせない
		return Endpoint{}, fmt.Errorf("%s path may contain only letters, digits and / . _ ~ -: %q", field, s)
	}
	port := map[string]int{"http": 80, "https": 443}[u.Scheme]
	if p := u.Port(); p != "" {
		port, err = strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 {
			return Endpoint{}, fmt.Errorf("%s has an invalid port: %q", field, s)
		}
	}
	return Endpoint{Scheme: u.Scheme, Host: u.Hostname(), Port: port, Path: u.Path, Local: isLocalHost(u.Hostname())}, nil
}

// llmPath は、llm.url のパス（エスケープした形）として受け付ける形。
var llmPath = regexp.MustCompile(`^[A-Za-z0-9/._~-]*$`)

// dnsName は、DNS の名前の形（ラベルは英数字とハイフン。ハイフンで始まらず終わらない）。
var dnsName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*$`)

// validHost は、host が DNS の名前か IP アドレス（ゾーンの付かないもの）か。
func validHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	return dnsName.MatchString(host)
}

// isLocalHost は、このマシンを指す名前か。名前の解決はしない（localhost.example.com などは外とみなす）。
func isLocalHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// Origin は scheme://host:port（パスなし）。Ollama の API（/api/...）はここから引く。
func (e Endpoint) Origin() string {
	return e.Scheme + "://" + net.JoinHostPort(e.Host, strconv.Itoa(e.Port))
}
