package launch

import (
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// OTelAuthDir は、OpenTelemetry の送り先の認証のフォルダ（dataDir は DataDir）。後ろの中継には、このフォルダだけをマウントする。
func OTelAuthDir(dataDir string) string { return filepath.Join(dataDir, "otel") }

// OTelAuthPath は、認証のファイル（Authorization の値。Basic … か Bearer …）。moatly login otel が書く。
func OTelAuthPath(dataDir string) string { return filepath.Join(OTelAuthDir(dataDir), "auth") }

// OTelAuthTarget は、後ろの中継のコンテナの中で、認証のフォルダ（OTelAuthDir）をマウントする場所。
// 認証は OTelAuthTarget/auth（containers/llm/service.go の規則 otel の secretFile。要求のたびに読む）。
const OTelAuthTarget = "/run/secrets/otel"

// OTelAgentEnv は、エージェント（goose）に渡す OpenTelemetry の環境変数。送り先は前の中継（goose が /v1/traces を足す）。
// 送るのは traces だけ（metrics・logs は none）。captureContent は設定の otel.capture_content。秘密は渡さない。
func OTelAgentEnv(r ServiceRelay, captureContent bool) map[string]string {
	env := map[string]string{
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://" + r.Front() + ":11434",
		"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
		"OTEL_TRACES_EXPORTER":        "otlp",
		"OTEL_METRICS_EXPORTER":       "none",
		"OTEL_LOGS_EXPORTER":          "none",
	}
	if captureContent {
		env["OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT"] = "true"
	}
	return env
}

// otelAuth は、認証のフォルダ（<data>/otel。無ければ 0700 で作る）を後ろの中継にマウントする指定を返す。
// 認証がまだ無くてもマウントする（認証の要らない受け手もある。あとで moatly login otel で置いた認証も見える）。
// フォルダがシンボリックリンクなら止める。認証のファイルの権限が広すぎれば止める。
func otelAuth(stateDir string) (sandbox.Mount, error) {
	return secretMount([]string{OTelAuthDir(stateDir)}, OTelAuthPath(stateDir), OTelAuthTarget, secretWords{
		folder: func(d string) string {
			return fmt.Sprintf("OpenTelemetry credentials folder %s must be a folder, not a symbolic link (remove it, then run moatly login otel)", d)
		},
		regular: func(p string) string {
			return fmt.Sprintf("OpenTelemetry credentials %s must be a regular file (not a link or folder)\nnext: remove it, then run moatly login otel", p)
		},
		open: func(p string) string {
			return fmt.Sprintf("OpenTelemetry credentials %s can be read by other users\nnext: chmod 600 %s (or save them again: moatly login otel)", p, p)
		},
	})
}

// OTelAuthStatus は、認証のファイル path の状態を、一覧（moatly config・doctor）に出す言い方で返す（中身は読まない。lstat だけ）。
// 使えない状態（権限が広い・ふつうのファイルでない・調べられない）なら ok は false。
func OTelAuthStatus(lstat func(string) (fs.FileInfo, error), path string) (status string, ok bool) {
	return secretStatus(lstat, path, "set", "moatly login otel")
}
