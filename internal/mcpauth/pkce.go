// Package mcpauth は、外の MCP の OAuth（ブラウザでのサインインと、ホストでのトークンの更新）を行う。
// トークンはホストのファイルにだけ置き、アクセストークンだけを中継が読むファイルに書く（ADR 0030）。
package mcpauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// NewVerifier は、PKCE の code_verifier（32 バイトの乱数の base64url。43 文字）。
func NewVerifier() string { return randomString(32) }

// Challenge は、verifier の S256 の code_challenge（SHA-256 の base64url、埋めなし）。
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// randomString は、n バイトの乱数の base64url（埋めなし）。
func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // crypto/rand.Read は失敗しない（Go 1.24〜）
	return base64.RawURLEncoding.EncodeToString(b)
}
