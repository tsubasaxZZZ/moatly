package launch

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/runtime"
	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// ServiceRelay は、外の MCP・OpenTelemetry の中継（前 moatly-svc-<Hash>・後ろ moatly-svcup-<Hash>）の宛先。
// 後ろの中継は 1 つの役割（LLM_ROLE=service）で、種類（Kind）ごとの規則は containers/llm/service.go の表にある（docs/adr/0035）。
type ServiceRelay struct {
	Kind       string // mcp | otel
	Name       string // 設定での名前（mcp だけ）
	URL        string // 設定に書いた URL（ハッシュを決める）
	Upstream   string // scheme://host:port（コンテナから見た宛先）
	HostHeader string // 宛先に送る Host ヘッダー
	Path       string // 設定の URL のパス（mcp は通すパス、otel は基点のパス）
	HostAccess bool   // このマシンの送り先（コンテナからホストに届く必要がある）
}

// MCPRelayFor は、外の MCP の中継の宛先を決める。hostName はコンテナからホストを指す名前。
func MCPRelayFor(m config.ResolvedMCP, hostName string) ServiceRelay {
	return serviceRelayFor("mcp", m.Name, m.URL, m.Endpoint, hostName)
}

// OTelRelayFor は、OpenTelemetry の中継の宛先を決める。hostName はコンテナからホストを指す名前。
func OTelRelayFor(o config.ResolvedOTel, hostName string) ServiceRelay {
	return serviceRelayFor("otel", "", o.URL, o.Endpoint, hostName)
}

func serviceRelayFor(kind, name, url string, ep config.Endpoint, hostName string) ServiceRelay {
	up := upstreamFor(ep, hostName)
	return ServiceRelay{Kind: kind, Name: name, URL: url, Upstream: up.origin, HostHeader: up.hostHeader, Path: ep.Path, HostAccess: up.hostAccess}
}

// Env は後ろの中継のコンテナに渡す環境変数（containers/llm/main.go の serviceConfigFromEnv が読む）。
// 渡すのは種類と宛先だけ。何を通すか・鍵の付け方は中継の表で決まる。秘密は渡さない。
func (r ServiceRelay) Env() map[string]string {
	env := map[string]string{
		"LLM_ROLE":        "service",
		"SVC_KIND":        r.Kind,
		"SVC_UPSTREAM":    r.Upstream,
		"SVC_HOST_HEADER": r.HostHeader,
		"SVC_PATH":        r.Path,
	}
	if r.Name != "" {
		env["SVC_NAME"] = r.Name
	}
	return env
}

// Hash は、この中継のハッシュ（ServiceHash）。
func (r ServiceRelay) Hash() string { return ServiceHash(r.Kind, r.URL) }

// Front は、前の中継（エージェントの内側のネットワークにいる）のコンテナの名前。エージェントからはこの名前で届く。
func (r ServiceRelay) Front() string { return ServiceContainer(r.Hash()) }

// URI は、柵の中から見た前の中継の宛先（MCP。エージェントの設定に書く。トークンは含まない）。前の中継は LLM と同じ :11434 で受ける。
func (r ServiceRelay) URI() string { return "http://" + r.Front() + ":11434" + r.Path }

// ServiceHash は、中継のハッシュ。式: 種類の行と URL（設定に書いたまま）の行を改行でつないだものの SHA-256 の先頭 12 桁の 16 進
// （tests/integration/main_test.go も同じ式）。種類を混ぜるので、MCP と OpenTelemetry が同じ URL でもぶつからない。
func ServiceHash(kind, url string) string {
	sum := sha256.Sum256([]byte(kind + "\n" + url))
	return hex.EncodeToString(sum[:])[:12]
}

// ServiceContainer は、中継のハッシュ hash の前の中継のコンテナの名前。
func ServiceContainer(hash string) string { return svcPrefix + hash }

// ServiceBackContainer は、後ろの中継（送り先に届くネットワークで、ソケットだけで待ち受ける）のコンテナの名前。
func ServiceBackContainer(hash string) string { return svcBackPrefix + hash }

// ServiceSocketVolume は、前と後ろの中継をつなぐソケットの名前付きボリュームの名前。
func ServiceSocketVolume(hash string) string { return svcSocketPrefix + hash }

// service は、起動で用意する中継 1 つと、その後ろの中継にマウントする鍵のフォルダ。
type service struct {
	relay  ServiceRelay
	secret sandbox.Mount
}

// serviceSecret は、中継の種類ごとの鍵のフォルダ（MCP は URL ごとのトークン、OpenTelemetry は認証）をマウントする指定を返す。
func serviceSecret(stateDir string, r ServiceRelay) (sandbox.Mount, error) {
	if r.Kind == "otel" {
		return otelAuth(stateDir)
	}
	return mcpToken(stateDir, r)
}

// serviceHashes は、中継のハッシュの一覧（組み合わせのハッシュに混ぜる）。
func serviceHashes(relays []ServiceRelay) []string {
	out := make([]string, len(relays))
	for i, r := range relays {
		out[i] = r.Hash()
	}
	return out
}

// serviceBackRequest は、後ろの中継の要求。どのネットワークで動くかは LLM の後ろの中継と同じ（relayBackRequest）。
func serviceBackRequest(s service, rootless bool) runtime.ServiceRequest {
	back := backRequest(ServiceBackContainer(s.relay.Hash()), ServiceSocketVolume(s.relay.Hash()), s.relay.Env(), s.relay.HostAccess, rootless)
	back.Mounts = []sandbox.Mount{s.secret}
	return back
}
