package launch

// テストリスト（LLM の証明書の確かめ方: llm.ca_file と llm.insecure_skip_verify）
//   [x] ReadCA は、PEM の証明書が 1 つ以上あるファイルの中身を返す
//   [x] ReadCA は、ファイルが無ければ、llm.ca_file とその場所を書いたエラー
//   [x] ReadCA は、PEM の証明書が 1 つも無ければエラー
//   [x] ReadCA は、シンボリックリンク・フォルダを断る（API キーと同じ。リンクの先を信頼しない）
//   [x] LLMTLSFor は、llm.ca_file があれば読んで CA に入れる。無ければ何も読まない
//   [x] CA があれば、IsOllama はその CA が署名した https に届く。別の CA なら届かない（確かめは保つ）
//   [x] RelayFor は、CA の中身の SHA-256 を中継に持たせ、Ollama かの確かめにも同じ CA を渡す
//   [x] 中継は、CA があれば LLM_CA_FILE（コンテナの中の場所）を渡す。無ければ渡さない
//   [x] CA の中身は中継のハッシュに入る（中身が変われば別の中継）。無ければ前と同じハッシュ。確かめない中継とも違う
//   [x] llmCA は、CA を <data>/llm-ca/<SHA-256>/ca.pem に置き、そのフォルダを後ろの中継に読み取り専用でマウントする指定を返す
//   [x] llmCA は、同じ CA なら置き直さない。フォルダがシンボリックリンクなら止める

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// testCA は、テストのための自己署名の CA の証明書（PEM）。
func testCA(t *testing.T, name string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// writeCA は、data を一時のフォルダの ca.pem に書き、その場所を返す。
func writeCA(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadCA_PEMの証明書があるファイルの中身を返す(t *testing.T) {
	want := testCA(t, "corp")
	got, err := ReadCA(writeCA(t, want))
	if err != nil || string(got) != string(want) {
		t.Errorf("ReadCA() = %q, %v; want ファイルの中身", got, err)
	}
}

func TestReadCA_ファイルが無ければllm_ca_fileとその場所を書いたエラー(t *testing.T) {
	p := filepath.Join(t.TempDir(), "missing.pem")
	_, err := ReadCA(p)
	if err == nil || !strings.Contains(err.Error(), "llm.ca_file") || !strings.Contains(err.Error(), p) {
		t.Errorf("ReadCA() error = %v, want llm.ca_file と %s", err, p)
	}
}

func TestReadCA_PEMの証明書が1つも無ければエラー(t *testing.T) {
	for name, data := range map[string]string{
		"空":      "",
		"文字だけ":   "this is not a certificate\n",
		"鍵だけ":    "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n",
		"壊れた証明書": "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n",
	} {
		_, err := ReadCA(writeCA(t, []byte(data)))
		if err == nil || !strings.Contains(err.Error(), "no PEM certificate") {
			t.Errorf("%s: ReadCA() error = %v, want \"no PEM certificate\"", name, err)
		}
	}
}

func TestReadCA_シンボリックリンクとフォルダを断る(t *testing.T) {
	real := writeCA(t, testCA(t, "corp"))
	link := filepath.Join(t.TempDir(), "link.pem")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]string{"リンク": link, "フォルダ": t.TempDir()} {
		_, err := ReadCA(p)
		if err == nil || !strings.Contains(err.Error(), "must be a regular file") {
			t.Errorf("%s: ReadCA() error = %v, want \"must be a regular file\"", name, err)
		}
	}
}

func TestLLMTLSFor_ca_fileがあれば読んでCAに入れ無ければ何も読まない(t *testing.T) {
	ca := testCA(t, "corp")
	ep := endpoint(t, "https://llm.example.com/v1")
	if got, err := LLMTLSFor(ep); err != nil || got.CA != nil || got.InsecureSkipVerify {
		t.Errorf("無いとき: LLMTLSFor() = %+v, %v; want 空", got, err)
	}
	ep.CAFile = writeCA(t, ca)
	if got, err := LLMTLSFor(ep); err != nil || string(got.CA) != string(ca) {
		t.Errorf("LLMTLSFor() = %+v, %v; want CA の中身", got, err)
	}
	ep.CAFile = filepath.Join(t.TempDir(), "missing.pem")
	if _, err := LLMTLSFor(ep); err == nil {
		t.Error("無いファイル: LLMTLSFor() error = nil")
	}
}

func TestIsOllama_CAがあればそのCAが署名したhttpsに届き別のCAなら届かない(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":"0.40.21"}`))
	}))
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if ok, err := IsOllama(srv.URL, LLMTLS{CA: ca}); !ok || err != nil {
		t.Errorf("その CA: %v, %v; want true, nil", ok, err)
	}
	if _, err := IsOllama(srv.URL, LLMTLS{CA: testCA(t, "another")}); err == nil {
		t.Error("別の CA なのに届いた")
	}
}

func TestRelayFor_CAの中身のSHA256を中継に持たせOllamaかの確かめにも同じCAを渡す(t *testing.T) {
	ca := testCA(t, "corp")
	var asked []string
	got, err := RelayFor(endpoint(t, "https://llm.example.com/v1"), LLMTLS{CA: ca}, "h", func(_ string, t LLMTLS) (bool, error) {
		asked = append(asked, string(t.CA))
		return false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(ca)
	if want := hex.EncodeToString(sum[:]); got.CAHash != want {
		t.Errorf("Relay.CAHash = %q, want %q", got.CAHash, want)
	}
	if len(asked) != 1 || asked[0] != string(ca) {
		t.Errorf("isOllama に渡した CA が違う: %q", asked)
	}
}

func TestRelay_Env_CAがあればLLM_CA_FILEを渡し無ければ渡さない(t *testing.T) {
	r := Relay{Mode: "openai", Upstream: "https://h:443", HostHeader: "h", Prefix: "/v1", Model: "m", CAHash: "abc"}
	if v := r.Env()["LLM_CA_FILE"]; v != "/run/moatly-ca/ca.pem" {
		t.Errorf("LLM_CA_FILE = %q, want /run/moatly-ca/ca.pem", v)
	}
	r.CAHash = ""
	if v, ok := r.Env()["LLM_CA_FILE"]; ok {
		t.Errorf("CA が無いのに LLM_CA_FILE = %q を渡す", v)
	}
}

func TestRelay_Hash_CAの中身はハッシュに入り無ければ前と同じ(t *testing.T) {
	r := Relay{Mode: "openai", Upstream: "https://h:443", HostHeader: "h", Prefix: "/v1", Model: "m"}
	sum := sha256.Sum256([]byte("openai\nhttps://h:443\nh\n/v1\nm"))
	if want := hex.EncodeToString(sum[:])[:12]; r.Hash() != want {
		t.Errorf("CA の無いハッシュ = %s, want 前と同じ %s", r.Hash(), want)
	}
	a, b, insecure := r, r, r
	a.CAHash, b.CAHash, insecure.InsecureSkipVerify = "aaaa", "bbbb", true
	if a.Hash() == r.Hash() || a.Hash() == b.Hash() || a.Hash() == insecure.Hash() {
		t.Errorf("ハッシュが重なる: なし %s, CA a %s, CA b %s, insecure %s", r.Hash(), a.Hash(), b.Hash(), insecure.Hash())
	}
}

func TestLLMCA_CAをデータの置き場所に置きそのフォルダを読み取り専用でマウントする指定を返す(t *testing.T) {
	state := t.TempDir()
	tls := LLMTLS{CA: testCA(t, "corp")}
	got, err := llmCA(state, tls)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(state, "llm-ca", tls.CAHash())
	if want := (sandbox.Mount{Source: dir, Target: "/run/moatly-ca", ReadOnly: true}); got != want {
		t.Errorf("llmCA() = %+v, want %+v", got, want)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "ca.pem")); err != nil || string(data) != string(tls.CA) {
		t.Errorf("置いた CA = %q, %v; want CA の中身", data, err)
	}
}

func TestLLMCA_同じCAなら置き直さずフォルダがシンボリックリンクなら止める(t *testing.T) {
	state := t.TempDir()
	tls := LLMTLS{CA: testCA(t, "corp")}
	m, err := llmCA(state, tls)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(filepath.Join(m.Source, "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := llmCA(state, tls); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(filepath.Join(m.Source, "ca.pem"))
	if err != nil || !os.SameFile(before, after) {
		t.Errorf("同じ CA なのに置き直した（動いている中継がマウントしているファイルを替えない）: %v", err)
	}
	if entries, _ := os.ReadDir(m.Source); len(entries) != 1 {
		t.Errorf("フォルダに ca.pem のほかのものが残った: %v", entries)
	}

	// llm-ca がリンクなら、リンクの先に書かない・マウントしない
	state2 := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(state2, "llm-ca")); err != nil {
		t.Fatal(err)
	}
	if _, err := llmCA(state2, tls); err == nil || !strings.Contains(err.Error(), "not a symbolic link") {
		t.Errorf("llm-ca がリンク: llmCA() error = %v, want \"not a symbolic link\"", err)
	}
}
