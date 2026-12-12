package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/tsubasaxZZZ/moatly/internal/config"
	"github.com/tsubasaxZZZ/moatly/internal/launch"
)

// LoginOTel は、OpenTelemetry の送り先の認証を人に打ち込んでもらい、<data>/otel/auth に 0600 で保存する。
// 既定は Basic（公開キーを見える形で、秘密キーを隠した入力で聞き、Basic base64(公開キー:秘密キー) を作る。Langfuse の形）。
// bearer なら、トークンを隠した入力で聞き、Bearer <トークン> にする。後ろの中継だけが読み、Authorization に付ける。
func LoginOTel(h SecretHost, bearer bool) error {
	if !h.refuseNonTerminal() {
		return ErrReported
	}
	p := launch.OTelAuthPath(launch.DataDir(h.Getenv, h.Home))
	if ok, err := h.confirmReplace(p, "moatly login otel", "OpenTelemetry credentials are already saved. Replace them?",
		"Kept the saved credentials."); !ok || err != nil {
		return err
	}
	value, err := h.readOTelAuth(bearer)
	if err != nil {
		return err
	}
	if err := saveKey(p, []byte(value)); err != nil {
		return err
	}
	fmt.Fprintf(h.Out, "Saved to %s (mode 0600).\nOnly the OpenTelemetry relay reads it. The agent never sees it.\n", short(h.Home, p))
	return nil
}

// otelToken は、Bearer のトークンとして受け付ける文字（中継の containers/llm と同じ。ヘッダーを差し込ませない）。
var otelToken = regexp.MustCompile(`^[A-Za-z0-9._~+/=:-]+$`)

// readOTelAuth は、Authorization の値（Basic … か Bearer …）を人に打ち込んでもらう。
func (h SecretHost) readOTelAuth(bearer bool) (string, error) {
	at := h.otelAt()
	if bearer {
		tok, err := h.readHidden("Bearer token for the OpenTelemetry endpoint"+at, "no token was entered; nothing was saved")
		if err != nil {
			return "", err
		}
		if !otelToken.Match(tok) {
			return "", errors.New("the token may contain only letters, digits and . _ ~ + / = : -; nothing was saved")
		}
		return "Bearer " + string(tok), nil
	}
	fmt.Fprintf(h.Out, "Public key (user name) for the OpenTelemetry endpoint%s: ", at)
	pk, err := h.In.ReadLine()
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	pk = strings.TrimSpace(pk)
	switch {
	case pk == "":
		return "", errors.New("no public key was entered; nothing was saved")
	case strings.Contains(pk, ":"):
		return "", errors.New("the public key (user name) must not contain :; nothing was saved")
	}
	sk, err := h.readHidden("Secret key (password)", "no secret key was entered; nothing was saved")
	if err != nil {
		return "", err
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(pk+":"+string(sk))), nil
}

// otelAt は、案内に添える「 at <otel.endpoint>」。設定を読めないか otel が無ければ空。
func (h SecretHost) otelAt() string {
	p, err := config.Path(h.Getenv, h.Home)
	if err != nil {
		return ""
	}
	cfg, err := config.Load(p)
	if err != nil || cfg.OTel.Endpoint == "" {
		return ""
	}
	return " at " + cfg.OTel.Endpoint
}
