//go:build integration

package integration

import "testing"

// TestIntegration は結合テストを順に流す（並べない。どれも同じ組み合わせの proxy などを使い、片付いたことも確かめるため）。
// 1 つだけ流すには -run 'TestIntegration/agent' などとする。
func TestIntegration(t *testing.T) {
	t.Run("net", testNet)
	t.Run("agent", func(t *testing.T) { runScript(t, "agent") })
	t.Run("workdir", func(t *testing.T) { runScript(t, "workdir") })
	t.Run("mcp", func(t *testing.T) { runScript(t, "mcp") })
	t.Run("oauth", func(t *testing.T) { runScript(t, "oauth") })
	t.Run("tls", func(t *testing.T) { runScript(t, "tls") })
	t.Run("otel", func(t *testing.T) { runScript(t, "otel") })
}
