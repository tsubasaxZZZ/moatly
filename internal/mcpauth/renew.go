package mcpauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/oauth2"
)

// ErrSignInAgain は、更新できず、人がサインインし直す必要があること。
var ErrSignInAgain = errors.New("the sign-in has ended; a person must sign in again")

// RenewAt は、アクセストークンを更新する時刻（受け取ってから期限までの半分。期限を知らなければ空）。
func (st State) RenewAt() time.Time {
	if st.ExpiresAt.IsZero() {
		return time.Time{}
	}
	return st.IssuedAt.Add(st.ExpiresAt.Sub(st.IssuedAt) / 2)
}

// Due は、now にアクセストークンを更新するか（期限の半分を過ぎた）。
func (st State) Due(now time.Time) bool {
	at := st.RenewAt()
	return !at.IsZero() && !now.Before(at)
}

// Renew は、期限の半分を過ぎていれば、リフレッシュトークンでアクセストークンを更新し、状態とトークンのファイルに書く。
// ほかの moatly と同時に更新しないよう、ファイルのロックの中で状態を読み直してから決める
// （リフレッシュトークンが置き換わる認可サーバーでは、古いものでの 2 度目の更新は断られる）。
func (s Store) Renew(ctx context.Context, c *http.Client, now time.Time) (renewed bool, err error) {
	unlock, err := s.Lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	st, err := s.Load()
	if err != nil {
		return false, err
	}
	if !st.Due(now) {
		return false, nil
	}
	if st.RefreshToken == "" {
		return false, fmt.Errorf("%w (the authorization server gave no refresh token)", ErrSignInAgain)
	}
	tok, err := Refresh(ctx, c, st.TokenEndpoint, st.Client, st.RefreshToken, st.Resource)
	var oe *OAuthError
	if errors.As(err, &oe) && (oe.Code == "invalid_grant" || oe.Code == "invalid_client" || oe.Code == "unauthorized_client") {
		return false, fmt.Errorf("%w (%v)", ErrSignInAgain, err)
	}
	if err != nil {
		return false, err
	}
	st = st.withToken(tok, now)
	// 新しいリフレッシュトークンを先に保存する（アクセストークンを書いたあとで止まっても失わない）
	if err := s.Save(st); err != nil {
		return false, err
	}
	return true, s.WriteAccessToken(tok.AccessToken)
}

// withToken は、受け取ったトークン tok を状態に入れたもの（リフレッシュトークンが返らなければ前のものを残す）。
func (st State) withToken(tok *oauth2.Token, now time.Time) State {
	st.IssuedAt = now
	st.ExpiresAt = time.Time{}
	if tok.ExpiresIn > 0 {
		st.ExpiresAt = now.Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	if tok.RefreshToken != "" {
		st.RefreshToken = tok.RefreshToken
	}
	return st
}

// Lock は、この URL のトークンを書き換えるためのロックを取る（<Dir>/lock の flock。プロセスが消えれば外れる）。
func (s Store) Lock() (unlock func(), err error) {
	if err := privateDirs(s.Dir); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, "lock"), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}
