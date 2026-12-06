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
}

// RelayFor は中継の宛先を決める。hostName はコンテナからホストを指す名前。
// isOllama は、ホストから見た URL が Ollama かどうかを確かめる。届かなければエラーを返す（openai とみなして進まない）。
func RelayFor(ep config.LLMEndpoint, hostName string, isOllama func(baseURL string) (bool, error)) (Relay, error) {
	up := upstreamFor(ep.Endpoint, hostName)
	r := Relay{
		Mode:       agent.ModeOpenAI,
		Upstream:   up.origin,
		HostHeader: up.hostHeader,
		Prefix:     strings.TrimRight(ep.Path, "/"),
		Model:      ep.Model,
		HostAccess: up.hostAccess,
	}
	origin := ep.Origin()
	ok, err := isOllama(origin)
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
	return map[string]string{
		"LLM_MODE":        r.Mode,
		"LLM_UPSTREAM":    r.Upstream,
		"LLM_HOST_HEADER": r.HostHeader,
		"LLM_PREFIX":      r.Prefix,
		"LLM_MODEL":       r.Model,
	}
}

// IsOllama は、baseURL が Ollama か（/api/version に version を返すか）を確かめる。
func IsOllama(baseURL string) (bool, error) {
	c := http.Client{Timeout: 3 * time.Second}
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
func (r Relay) Hash() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{r.Mode, r.Upstream, r.HostHeader, r.Prefix, r.Model}, "\n")))
	return hex.EncodeToString(sum[:])[:12]
}

// RelayContainer は、中継 hash のコンテナの名前。
func RelayContainer(hash string) string { return relayPrefix + hash }
