package launch

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/sandbox"
)

// LLMTLS は、https の LLM の証明書の確かめ方（docs/adr/0032）。
// 後ろの中継・起動のときの Ollama の判定・moatly doctor が、同じ値で確かめる。
type LLMTLS struct {
	// InsecureSkipVerify は、証明書を確かめない（llm.insecure_skip_verify）
	InsecureSkipVerify bool
	// CA は、手元の CA の一覧に加えて信頼する CA（llm.ca_file の中身。PEM）。nil なら足さない
	CA []byte
}

// LLMTLSFor は、設定の LLM の証明書の確かめ方を決める。
func LLMTLSFor(ep config.LLMEndpoint) (LLMTLS, error) {
	t := LLMTLS{InsecureSkipVerify: ep.InsecureSkipVerify}
	if ep.CAFile == "" {
		return t, nil
	}
	ca, err := ReadCA(ep.CAFile)
	if err != nil {
		return LLMTLS{}, err
	}
	t.CA = ca
	return t, nil
}

// Transport は、t のとおりに証明書を確かめる Transport。何も設定が無ければ nil（http.Client は初期値の Transport を使う）。
// CA があれば、手元（ホスト）の CA の一覧に足して確かめる（後ろの中継は、イメージの CA の一覧に同じ CA を足す）。
func (t LLMTLS) Transport() http.RoundTripper {
	var cfg *tls.Config
	switch {
	case t.InsecureSkipVerify:
		cfg = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // 利用者が選んだ設定
	case t.CA != nil:
		pool, err := x509.SystemCertPool()
		if err != nil {
			// 手元の一覧が読めなければ、足す CA だけで確かめる（狭いほう）
			pool = x509.NewCertPool()
		}
		pool.AppendCertsFromPEM(t.CA)
		cfg = &tls.Config{RootCAs: pool}
	default:
		return nil
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = cfg
	return tr
}

// CAHash は、CA の中身の SHA-256（16 進）。CA が無ければ空。中継のハッシュと、CA を置くフォルダの名前に使う。
func (t LLMTLS) CAHash() string {
	if t.CA == nil {
		return ""
	}
	sum := sha256.Sum256(t.CA)
	return hex.EncodeToString(sum[:])
}

// maxCA は、llm.ca_file として読む大きさの上限（CA の束でも数百 KB）。
const maxCA = 4 << 20

// ReadCA は、llm.ca_file のファイル path（絶対パス）を読み、中身（PEM）を返す。
// ふつうのファイルでなければ断る（API キーと同じく、シンボリックリンクの先を信頼しない）。PEM の証明書が 1 つも無ければエラー。
// 起動と moatly doctor が同じ確かめに使う。何も書かない。
func ReadCA(path string) ([]byte, error) {
	fail := func(what string) ([]byte, error) {
		return nil, fmt.Errorf("llm.ca_file: %s %s", path, what)
	}
	li, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fail("does not exist")
	}
	if err != nil {
		return nil, fmt.Errorf("llm.ca_file: %w", err)
	}
	if !li.Mode().IsRegular() {
		return fail("must be a regular file (not a symbolic link or folder)")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("llm.ca_file: %w", err)
	}
	defer f.Close()
	// 確かめたあとで、リンクなどに差し替えられていないか
	if fi, err := f.Stat(); err != nil || !os.SameFile(li, fi) {
		return fail("changed while moatly was reading it")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCA+1))
	if err != nil {
		return nil, fmt.Errorf("llm.ca_file: %w", err)
	}
	if len(data) > maxCA {
		return fail("is too large for a CA certificate file")
	}
	if !x509.NewCertPool().AppendCertsFromPEM(data) {
		return fail("has no PEM certificate (it must hold one or more CA certificates, each starting with -----BEGIN CERTIFICATE-----)")
	}
	return data, nil
}

// CADirTarget は、後ろの中継のコンテナの中で、llm.ca_file の CA を置いたフォルダをマウントする場所。
// CA は CADirTarget/ca.pem（中継が起動のときに 1 回読む。containers/llm の LLM_CA_FILE）。
const CADirTarget = "/run/moatly-ca"

// caFileName は、CA を置くフォルダの中での、CA のファイルの名前。
const caFileName = "ca.pem"

// llmCA は、CA を stateDir/llm-ca/<CA の中身の SHA-256>/ca.pem に置き（フォルダは 0700、ファイルは 0600）、
// そのフォルダを後ろの中継にマウントする指定を返す。API キー（llmKey）と同じく、moatly の置き場所のフォルダをマウントする。
// 人のファイルをそのままマウントしないのは、(1) 確かめてハッシュにした中身と、中継が読む中身を同じにするため、
// (2) Mac の Podman machine が VM に見せるのはホームの下だけなので、/etc などに置いた CA が見えないため、
// (3) Podman の relabel=shared で、人のファイルの SELinux のラベルを書き換えないため。
// 中身ごとにフォルダを分けるので、CA が変わればマウント元も中継も別になる。
func llmCA(stateDir string, t LLMTLS) (sandbox.Mount, error) {
	base := filepath.Join(stateDir, "llm-ca")
	dir := filepath.Join(base, t.CAHash())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return sandbox.Mount{}, err
	}
	for _, d := range []string{base, dir} {
		if di, err := os.Lstat(d); err != nil || !di.IsDir() {
			return sandbox.Mount{}, fmt.Errorf("CA folder %s must be a folder, not a symbolic link (remove it, then start moatly again)", d)
		}
	}
	mount := sandbox.Mount{Source: dir, Target: CADirTarget, ReadOnly: true}
	p := filepath.Join(dir, caFileName)
	if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() {
		if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, t.CA) {
			// 同じ中身がもうある（動いている中継がマウントしている）。置き直さない
			return mount, nil
		}
	}
	// 途中まで書いたファイルを中継に読ませないよう、一時のファイルに書いてから置き換える
	tmp, err := os.CreateTemp(dir, ".ca-*") // CreateTemp は 0600 で作る
	if err != nil {
		return sandbox.Mount{}, err
	}
	defer os.Remove(tmp.Name()) // 置き換えたあとは何もしない
	if _, err := tmp.Write(t.CA); err != nil {
		tmp.Close()
		return sandbox.Mount{}, err
	}
	if err := tmp.Close(); err != nil {
		return sandbox.Mount{}, err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return sandbox.Mount{}, err
	}
	return mount, nil
}
