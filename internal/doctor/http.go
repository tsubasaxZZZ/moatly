package doctor

import (
	"io"
	"net/http"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

// maxBody は、LLM の一覧として読む本文の上限。
const maxBody = 1 << 20

// HTTPGet は url を GET し、状態コードと本文（maxBody まで）を返す。起動の判定（IsOllama）と同じく 3 秒で諦める。
// https の証明書は t のとおりに確かめる（中継と同じ確かめ方で問い合わせる）。
func HTTPGet(url string, t launch.LLMTLS) (int, []byte, error) {
	c := http.Client{
		Timeout:   3 * time.Second,
		Transport: t.Transport(),
		// 問い合わせるのは LLM の URL だけ（リダイレクトで別の宛先に行かない）
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := c.Get(url)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	return resp.StatusCode, body, err
}
