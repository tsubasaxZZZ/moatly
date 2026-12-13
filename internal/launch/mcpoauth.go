package launch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tsubasaxZZZ/moatly/internal/mcpauth"
)

// mcpRenewer は、サインイン済みの MCP のアクセストークンを、期限の半分で更新する（ホストの moatly が行う。ADR 0030）。
// リフレッシュトークンはホストの <data>/mcp-oauth/ にだけあり、中継にはアクセストークンのファイルしか見せない。
type mcpRenewer struct {
	http   *http.Client
	data   string
	mcps   []ServiceRelay
	stderr io.Writer
	warned map[string]string // URL ごとに最後に出した警告（同じ警告を繰り返さない）
	ended  map[string]bool   // サインインし直しが要る URL（もう更新を試さない）
}

func newMCPRenewer(c *http.Client, data string, mcps []ServiceRelay, stderr io.Writer) *mcpRenewer {
	if c == nil {
		c = http.DefaultClient
	}
	return &mcpRenewer{http: c, data: data, mcps: mcps, stderr: stderr, warned: map[string]string{}, ended: map[string]bool{}}
}

// renew は、期限の半分を過ぎたアクセストークンを更新する。失敗しても止めず、人がすること（moatly mcp login）を警告で出す。
func (r *mcpRenewer) renew(ctx context.Context, now time.Time) {
	for _, m := range r.mcps {
		if r.ended[m.URL] {
			continue
		}
		s := MCPOAuthStore(r.data, m.URL)
		st, err := s.Load()
		if errors.Is(err, fs.ErrNotExist) || (err == nil && !st.Due(now)) {
			continue // サインインしていない（固定のトークンか認証なし）か、まだ更新しなくてよい
		}
		if err == nil {
			_, err = s.Renew(ctx, r.http, now) // ロックの中で読み直し、ほかの moatly が更新済みなら何もしない
		}
		if err == nil {
			delete(r.warned, m.URL)
			continue
		}
		if errors.Is(err, mcpauth.ErrSignInAgain) {
			r.ended[m.URL] = true
		}
		msg := fmt.Sprintf("warning: could not renew the sign-in for the MCP server %s: %s\nnext: a person runs moatly mcp login %s (outside the sandbox)\n",
			m.Name, strings.ReplaceAll(err.Error(), "\n", "; "), m.Name)
		if r.warned[m.URL] != msg {
			r.warned[m.URL] = msg
			fmt.Fprint(r.stderr, msg)
		}
	}
}

// watch は、every ごとに renew する（エージェントが動いているあいだ）。返す関数で止め、止まるまで待つ。
func (r *mcpRenewer) watch(every time.Duration, now func() time.Time) (stop func()) {
	if every <= 0 {
		every = 5 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				r.renew(ctx, now())
			}
		}
	}()
	return func() { cancel(); wg.Wait() }
}
