// Package launch は、部品（設定・計画・エージェントの定義・ランタイムの引数）をつないで、
// 柵の中でエージェントを起動する。
package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/agent"
	"github.com/tsubasaxZZZ/moatly/internal/config"
)

// Relay は、LLM の中継のコンテナ（moatly-llm-<Hash>）の宛先と model。
type Relay struct {
	Mode       string // ollama か openai
	Upstream   string // scheme://host:port（コンテナから見た宛先）
	HostHeader string // 宛先に送る Host ヘッダー
	Prefix     string // OpenAI 互換の API のパス（例 /v1）
	Model      string // 上流に送る model（中継が本文の model をこれに書き換える）
	HostAccess bool   // このマシンの LLM（コンテナからホストに届く必要がある）
	// InsecureSkipVerify は、https の上流の証明書を確かめない（llm.insecure_skip_verify）
	InsecureSkipVerify bool
	// CAHash は、上流の証明書を確かめるのに足す CA（llm.ca_file）の中身の SHA-256（16 進）。足さなければ空
	CAHash string
}

// RelayFor は中継の宛先を決める。hostName はコンテナからホストを指す名前。
// isOllama は、ホストから見た URL が Ollama かどうかを、中継と同じ証明書の確かめ方 t で確かめる。届かなければエラーを返す（openai とみなして進まない）。
func RelayFor(ep config.LLMEndpoint, t LLMTLS, hostName string, isOllama func(baseURL string, t LLMTLS) (bool, error)) (Relay, error) {
	up := upstreamFor(ep.Endpoint, hostName)
	r := Relay{
		Mode:       agent.ModeOpenAI,
		Upstream:   up.origin,
		HostHeader: up.hostHeader,
		Prefix:     strings.TrimRight(ep.Path, "/"),
		Model:      ep.Model,
		HostAccess: up.hostAccess,
		// 証明書を確かめるかは、ホストからの確かめ（isOllama）と中継とで揃える
		InsecureSkipVerify: t.InsecureSkipVerify,
		CAHash:             t.CAHash(),
	}
	origin := ep.Origin()
	ok, err := isOllama(origin, t)
	if err != nil {
		return Relay{}, fmt.Errorf("cannot reach %s: %w", origin, err)
	}
	if ok {
		r.Mode = agent.ModeOllama
	}
	return r, nil
}

// upstream は、後ろの中継から見た宛先。
type upstream struct {
	origin     string // scheme://host:port（コンテナから見た宛先）
	hostHeader string // 宛先に送る Host ヘッダー
	hostAccess bool   // このマシン（コンテナからホストに届く必要がある）
}

// upstreamFor は、設定の宛先 ep を、後ろの中継から見た宛先にする。hostName はコンテナからホストを指す名前。
// Host ヘッダーは、ポートが初期値ならホスト名だけ。このマシンの宛先は hostName に置き換え、
// Host ヘッダーは localhost:<port> のまま（Ollama は localhost 以外の Host を拒むことがある）。
func upstreamFor(ep config.Endpoint, hostName string) upstream {
	port := strconv.Itoa(ep.Port)
	u := upstream{origin: ep.Origin(), hostHeader: net.JoinHostPort(ep.Host, port)}
	if (ep.Scheme == "https" && ep.Port == 443) || (ep.Scheme == "http" && ep.Port == 80) {
		u.hostHeader = ep.Host
	}
	if ep.Local {
		u.origin = ep.Scheme + "://" + net.JoinHostPort(hostName, port)
		u.hostHeader = "localhost:" + port
		u.hostAccess = true
	}
	return u
}

// Env は中継のコンテナに渡す環境変数（containers/llm/main.go が読む）。
func (r Relay) Env() map[string]string {
	env := map[string]string{
		"LLM_MODE":        r.Mode,
		"LLM_UPSTREAM":    r.Upstream,
		"LLM_HOST_HEADER": r.HostHeader,
		"LLM_PREFIX":      r.Prefix,
		"LLM_MODEL":       r.Model,
	}
	if r.InsecureSkipVerify {
		env["LLM_INSECURE_SKIP_VERIFY"] = "1"
	}
	if r.CAHash != "" {
		env["LLM_CA_FILE"] = CADirTarget + "/" + caFileName
	}
	return env
}

// IsOllama は、baseURL が Ollama か（/api/version に version を返すか）を確かめる。
// https の証明書は t のとおりに確かめる（中継と同じ相手に同じ確かめ方で届くか）。
func IsOllama(baseURL string, t LLMTLS) (bool, error) {
	c := http.Client{Timeout: 3 * time.Second, Transport: t.Transport()}
	resp, err := c.Get(baseURL + "/api/version")
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	body := io.LimitReader(resp.Body, 4096)
	return resp.StatusCode == http.StatusOK && json.NewDecoder(body).Decode(&v) == nil && v.Version != "", nil
}

// Hash は、中継の中身（mode・上流・Host ヘッダー・prefix・model）のハッシュ（12 桁の 16 進）。
// 改行でつないだものの SHA-256 の先頭 12 桁（tests/integration/main_test.go も同じ式で名前を出す）。キーは入れない。
// HostAccess は上流から決まるので入れない。
// InsecureSkipVerify なら最後に行 insecure を足す（確かめない中継を別のものにする。false なら前と同じ名前のまま）。
// CAHash があれば最後に行 ca:<CA の中身の SHA-256> を足す（CA の中身が変われば別の中継。無ければ前と同じ名前のまま）。
func (r Relay) Hash() string {
	parts := []string{r.Mode, r.Upstream, r.HostHeader, r.Prefix, r.Model}
	if r.InsecureSkipVerify {
		parts = append(parts, "insecure")
	}
	if r.CAHash != "" {
		parts = append(parts, "ca:"+r.CAHash)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])[:12]
}

// InsecureWarning は、証明書を確かめないときに起動が標準エラーに出す警告（url は llm.url）。
func InsecureWarning(url string) string {
	return "WARNING: not verifying the TLS certificate of " + url + " (llm.insecure_skip_verify).\n" +
		"Whoever can get onto the path to that server (with a spoofed DNS answer, or a machine in the middle) receives what the agent sends and the API key."
}

// RelayContainer は、中継 hash のコンテナの名前。
func RelayContainer(hash string) string { return relayPrefix + hash }
