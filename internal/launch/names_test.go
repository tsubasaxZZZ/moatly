package launch

// テストリスト（宛先の組み合わせごとの名前）
//   [x] 組み合わせのハッシュは 12 桁の 16 進
//   [x] 並べる順・大文字と小文字・重複が違っても、宛先が同じなら同じハッシュ
//   [x] 宛先が違えば違うハッシュ。空（プロファイル無し）も 1 つの組み合わせ
//   [x] ネットワークは moatly-internal-<hash>、proxy は moatly-proxy-<hash>
//   [x] 中継（のハッシュ）が違えば、宛先が同じでも違う組み合わせ（同じ内側のネットワークに中継が 2 つ並ばない）
//   [x] 式は「並べた宛先の行と relay=<中継のハッシュ> の行を改行でつないだものの SHA-256 の先頭 12 桁」（tests/integration/main_test.go と同じ）

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"testing"
)

func TestSetHash_12桁の16進(t *testing.T) {
	if h := SetHash([]string{"docs.redhat.com:443"}, "r1"); !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(h) {
		t.Errorf("SetHash() = %q, want 12 桁の 16 進", h)
	}
}

func TestSetHash_順と大文字小文字と重複が違っても宛先が同じなら同じ(t *testing.T) {
	a := SetHash([]string{"docs.redhat.com:443", "example.com:443"}, "r1")
	b := SetHash([]string{"Example.com:443", "docs.redhat.com:443", "example.com:443"}, "r1")
	if a != b {
		t.Errorf("SetHash() = %q, %q, want 同じ", a, b)
	}
}

func TestSetHash_宛先が違えば違い空も1つの組み合わせ(t *testing.T) {
	empty := SetHash(nil, "r1")
	if empty == "" || empty != SetHash([]string{}, "r1") {
		t.Errorf("空のハッシュ = %q, want 空でない同じ値", empty)
	}
	if a := SetHash([]string{"docs.redhat.com:443"}, "r1"); a == empty || a == SetHash([]string{"example.com:443"}, "r1") {
		t.Errorf("宛先が違うのに同じハッシュ: %q", a)
	}
}

func TestSetNames_ネットワークとproxyの名前(t *testing.T) {
	if got := InternalNetwork("0123456789ab"); got != "moatly-internal-0123456789ab" {
		t.Errorf("InternalNetwork() = %q", got)
	}
	if got := ProxyContainer("0123456789ab"); got != "moatly-proxy-0123456789ab" {
		t.Errorf("ProxyContainer() = %q", got)
	}
}

func TestSetHash_中継が違えば宛先が同じでも違う組み合わせ(t *testing.T) {
	if SetHash(nil, "r1") == SetHash(nil, "r2") || SetHash([]string{"a:443"}, "r1") == SetHash([]string{"a:443"}, "r2") {
		t.Error("中継が違うのに同じハッシュ")
	}
}

func TestSetHash_式は宛先の行とrelayの行をつないだもののSHA256(t *testing.T) {
	sha := func(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:])[:12] }
	if got, want := SetHash(nil, "0123456789ab"), sha("relay=0123456789ab"); got != want {
		t.Errorf("SetHash(nil) = %q, want %q", got, want)
	}
	if got, want := SetHash([]string{"b.com:443", "A.com:443"}, "0123456789ab"), sha("a.com:443\nb.com:443\nrelay=0123456789ab"); got != want {
		t.Errorf("SetHash() = %q, want %q", got, want)
	}
}
