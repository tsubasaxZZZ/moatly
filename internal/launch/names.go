package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// moatly が作るネットワーク・コンテナ・イメージの名前。
// 内側のネットワークと proxy は、宛先の組み合わせごとに作る（InternalNetwork・ProxyContainer）。
const (
	NetworkEgress = "moatly-egress" // 出口のコンテナだけをつなぐ、外に出られるネットワーク
	ProxyName     = "moatly-proxy"  // 外への出口（許可リストの宛先だけ）。各内側のネットワークの上での proxy の別名
	RelayName     = "moatly-llm"    // LLM の中継の、内側のネットワークの上での別名（前の版の中継のコンテナの名前でもある）。中継は上流ごとに RelayContainer

	AgentImage = "localhost/moatly-agent"
	ProxyImage = "localhost/moatly-proxy"
	RelayImage = "localhost/moatly-llm"

	// AgentUser は、エージェントのコンテナを動かすユーザー（containers/agent/Containerfile の agent）。
	// プロファイルの containerfile で USER root にされても、root では動かさない。
	AgentUser = "1000:1000"

	// HashLabel は、イメージとコンテナの元になった定義・引数のハッシュのラベル。同じなら作り直さない。
	HashLabel = "moatly.hash"
	// ProfilesLabel・EgressLabel は、proxy を作ったときのプロファイルの名前と宛先（moatly down の表示だけに使う）。
	ProfilesLabel = "moatly.profiles"
	EgressLabel   = "moatly.egress"
	// LeaseLabel は、エージェントのコンテナを起動した moatly のリースの名前（置き去りを見分けるのに使う）。
	LeaseLabel = "moatly.lease"
	// StoreLabel は、エージェントのコンテナを起動した moatly の置き場所の識別（StoreID）。
	// 置き去りと判定してよいのは、自分と同じ置き場所のものだけ（リースは置き場所ごとにあるため）。
	StoreLabel = "moatly.store"

	agentPrefix    = "moatly-agent-"
	internalPrefix = "moatly-internal-"
	proxyPrefix    = "moatly-proxy-"
	relayPrefix    = "moatly-llm-"
	// relayBackPrefix・relaySocketPrefix は、後ろの中継と、前と後ろをつなぐソケットのボリューム（relayPrefix の形には当たらない）
	relayBackPrefix   = "moatly-llmup-"
	relaySocketPrefix = "moatly-llmsock-"
	// svcPrefix・svcBackPrefix・svcSocketPrefix は、外の MCP・OpenTelemetry の前と後ろの中継と、そのソケットのボリューム
	// （種類と URL ごと。ServiceHash）
	svcPrefix       = "moatly-svc-"
	svcBackPrefix   = "moatly-svcup-"
	svcSocketPrefix = "moatly-svcsock-"
	// legacyMCP*・legacyOTel* は、v0.4.0 以前の外の MCP・OpenTelemetry の中継の名前（片付けだけで見る。新しい起動では作らない）
	legacyMCPPrefix        = "moatly-mcp-"
	legacyMCPBackPrefix    = "moatly-mcpup-"
	legacyMCPSocketPrefix  = "moatly-mcpsock-"
	legacyOTelPrefix       = "moatly-otel-"
	legacyOTelBackPrefix   = "moatly-otelup-"
	legacyOTelSocketPrefix = "moatly-otelsock-"
	// legacyInternal は、前の版の（組み合わせで分けない）内側のネットワーク。新しい起動では使わない。
	legacyInternal = "moatly-internal"
)

// SetHash は、宛先の組み合わせ（egress の一覧）と LLM の中継（relay は Relay.Hash）と、外の MCP・OpenTelemetry の中継
// （svc は ServiceRelay.Hash）のハッシュ（12 桁の 16 進）。
// プロファイルの名前ではなく宛先の中身で決める。小文字に揃えて並べ、重複を除いてから作るので、
// 書き方や順が違っても宛先が同じなら同じネットワークと proxy を使う。
// 中継を混ぜるので、1 つの内側のネットワークにつながる中継は 1 つに決まる（別名 moatly-llm が 1 つに決まる）。
// MCP・OpenTelemetry の中継も混ぜるので、それを使わない起動のエージェントが、ほかの起動の中継に届かない。
// 式: 並べた宛先の行のあとに relay=<relay> の行と、並べて重複を除いた svc=<中継のハッシュ> の行（無ければ無し）を足し、
// 改行でつないだものの SHA-256 の先頭 12 桁（tests/integration/main_test.go も同じ式）。
func SetHash(egress []string, relay string, svc ...string) string {
	set := make([]string, 0, len(egress))
	for _, e := range egress {
		e = strings.ToLower(e)
		if !slices.Contains(set, e) {
			set = append(set, e)
		}
	}
	sort.Strings(set)
	set = append(set, "relay="+relay)
	svcs := slices.Clone(svc)
	sort.Strings(svcs)
	for _, h := range slices.Compact(svcs) {
		set = append(set, "svc="+h)
	}
	sum := sha256.Sum256([]byte(strings.Join(set, "\n")))
	return hex.EncodeToString(sum[:])[:12]
}

// InternalNetwork は、組み合わせ hash のエージェントをつなぐ内側のネットワークの名前。
func InternalNetwork(hash string) string { return internalPrefix + hash }

// ProxyContainer は、組み合わせ hash の proxy のコンテナの名前。
func ProxyContainer(hash string) string { return proxyPrefix + hash }

// StoreID は、置き場所 dir の識別（絶対パスの SHA-256 の先頭 12 桁の 16 進）。
func StoreID(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	sum := sha256.Sum256([]byte(filepath.Clean(dir)))
	return hex.EncodeToString(sum[:])[:12]
}

// RelayBackContainer は、中継 hash の後ろの中継（LLM に届くネットワークで、ソケットだけで待ち受ける）のコンテナの名前。
func RelayBackContainer(hash string) string { return relayBackPrefix + hash }

// RelaySocketVolume は、中継 hash の前と後ろをつなぐソケットの名前付きボリュームの名前。
func RelaySocketVolume(hash string) string { return relaySocketPrefix + hash }
