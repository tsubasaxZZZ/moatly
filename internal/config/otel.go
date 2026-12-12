package config

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// OTel は、エージェント（goose）の OpenTelemetry の送り先（設定ファイルの otel: だけ。プロファイル・環境変数では変えられない）。
// 設定ファイルに書くことを、その宛先への承認とみなす（docs/adr/0034-otel-through-the-relay.md）。
type OTel struct {
	// Endpoint は、OTLP/HTTP の基点（goose が /v1/traces などを足す）。空なら何も起動しない
	Endpoint string `yaml:"endpoint"`
	// Headers は、上流に付けるヘッダー（秘密でないものだけ。認証は moatly login otel）
	Headers map[string]string `yaml:"headers,omitempty"`
	// Signals は、送る信号（traces・metrics・logs）。書かなければ traces だけ
	Signals []string `yaml:"signals,omitempty"`
	// CaptureContent は、LLM とのやりとりの中身も span に入れさせる（goose の OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT）
	CaptureContent bool `yaml:"capture_content,omitempty"`
}

// ResolvedOTel は、起動で使う OpenTelemetry の送り先（設定ファイルの otel:）。
type ResolvedOTel struct {
	URL            string // 設定に書いた endpoint（末尾の / を除いたもの）
	Endpoint       Endpoint
	Headers        map[string]string // 上流に付けるヘッダー（秘密でないもの）
	Signals        []string          // 送る信号（traces・metrics・logs）
	CaptureContent bool
}

// OTelSignals は、送れる信号（OTLP/HTTP のパス /v1/<信号> になる）。
var OTelSignals = []string{"traces", "metrics", "logs"}

// headerName は、ヘッダーの名前に使える形（RFC 9110 の token）。
var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// authHeaders は、otel.headers に書けない認証のヘッダー（秘密は設定ファイルではなく moatly login otel で置く）。小文字で比べる。
var authHeaders = []string{"authorization", "proxy-authorization", "cookie", "x-api-key", "api-key"}

// relayHeaders は、otel.headers に書けない、中継と HTTP が決めるヘッダー。小文字で比べる。
var relayHeaders = []string{"host", "content-type", "content-length", "content-encoding", "transfer-encoding", "connection",
	"keep-alive", "te", "trailer", "upgrade", "proxy-connection"}

// validateOTel は、otel: の項目を確かめる。
func validateOTel(o OTel) error {
	if o.Endpoint == "" {
		if len(o.Headers) > 0 || o.Signals != nil || o.CaptureContent {
			return fmt.Errorf("otel.endpoint is required when other otel fields are set")
		}
		return nil
	}
	if _, err := ParseOTelURL(o.Endpoint); err != nil {
		return err
	}
	if o.Signals != nil && len(o.Signals) == 0 {
		return fmt.Errorf("otel.signals must list at least one of %s (or be left out for traces only)", strings.Join(OTelSignals, ", "))
	}
	for i, s := range o.Signals {
		if !slices.Contains(OTelSignals, s) {
			return fmt.Errorf("otel.signals: unknown signal %q (use %s)", s, strings.Join(OTelSignals, ", "))
		}
		if slices.Contains(o.Signals[:i], s) {
			return fmt.Errorf("otel.signals: %q is listed twice", s)
		}
	}
	names := make([]string, 0, len(o.Headers))
	for n := range o.Headers {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		lower := strings.ToLower(n)
		switch {
		case !headerName.MatchString(n):
			return fmt.Errorf("otel.headers: invalid header name %q", n)
		case slices.Contains(authHeaders, lower):
			return fmt.Errorf("otel.headers: %s holds a secret and cannot be written in the settings file; "+
				"a person saves the credentials with moatly login otel", n)
		case slices.Contains(relayHeaders, lower):
			return fmt.Errorf("otel.headers: %s is set by moatly's relay and cannot be written", n)
		case strings.ContainsFunc(o.Headers[n], func(r rune) bool { return r < 0x20 && r != '\t' || r == 0x7f }):
			return fmt.Errorf("otel.headers: the value of %s contains a control character", n)
		}
	}
	return nil
}

// ParseOTelURL は、otel.endpoint を分解する（形は MCP のサーバーの URL と同じ。末尾の / は除く）。
// このマシンの外は https だけ（認証の秘密や trace の中身を平文で外に送らない）。
func ParseOTelURL(s string) (Endpoint, error) {
	ep, err := parseURL("otel.endpoint", strings.TrimRight(s, "/"))
	if err != nil {
		return Endpoint{}, err
	}
	if !ep.Local && ep.Scheme != "https" {
		return Endpoint{}, fmt.Errorf("otel.endpoint must use https:// outside this machine: %q", s)
	}
	return ep, nil
}

// ResolveOTel は、設定ファイルの otel: から、起動で使う送り先を決める（otel が無ければ nil。Load で確かめた設定のもの）。
func (c Config) ResolveOTel() *ResolvedOTel { return resolveOTel(c.OTel) }

// resolveOTel は、設定ファイルの otel: から、起動で使う送り先を決める（endpoint が空なら nil。validateOTel で確かめたもの）。
func resolveOTel(o OTel) *ResolvedOTel {
	if o.Endpoint == "" {
		return nil
	}
	ep, _ := ParseOTelURL(o.Endpoint)
	signals := o.Signals
	if len(signals) == 0 {
		signals = []string{"traces"}
	}
	return &ResolvedOTel{URL: strings.TrimRight(o.Endpoint, "/"), Endpoint: ep, Headers: o.Headers, Signals: signals, CaptureContent: o.CaptureContent}
}
