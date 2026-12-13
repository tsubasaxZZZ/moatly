package config

import (
	"fmt"
	"strings"
)

// OTel は、エージェント（goose）の OpenTelemetry の送り先（設定ファイルの otel: だけ。プロファイル・環境変数では変えられない）。
// 設定ファイルに書くことを、その宛先への承認とみなす（docs/adr/0034-otel-through-the-relay.md）。送るのは traces だけ。
// 前の版の headers・signals は削った（書けば知らない項目のエラー。docs/adr/0035）。
type OTel struct {
	// Endpoint は、OTLP/HTTP の基点（goose が /v1/traces を足す）。空なら何も起動しない
	Endpoint string `yaml:"endpoint"`
	// CaptureContent は、LLM とのやりとりの中身も span に入れさせる（goose の OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT）
	CaptureContent bool `yaml:"capture_content,omitempty"`
}

// ResolvedOTel は、起動で使う OpenTelemetry の送り先（設定ファイルの otel:）。
type ResolvedOTel struct {
	URL            string // 設定に書いた endpoint（末尾の / を除いたもの）
	Endpoint       Endpoint
	CaptureContent bool
}

// validateOTel は、otel: の項目を確かめる。
func validateOTel(o OTel) error {
	if o.Endpoint == "" {
		if o.CaptureContent {
			return fmt.Errorf("otel.endpoint is required when other otel fields are set")
		}
		return nil
	}
	_, err := ParseOTelURL(o.Endpoint)
	return err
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
	return &ResolvedOTel{URL: strings.TrimRight(o.Endpoint, "/"), Endpoint: ep, CaptureContent: o.CaptureContent}
}
