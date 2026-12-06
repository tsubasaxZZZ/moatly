package mcpauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Client は、認可サーバーに登録したクライアント。
type Client struct {
	ID         string `json:"client_id"`
	Secret     string `json:"client_secret,omitempty"`
	AuthMethod string `json:"token_endpoint_auth_method,omitempty"`
	Kind       string `json:"kind,omitempty"`
}

// Register は、認可サーバーに moatly を公開のクライアント（秘密なし）として登録する（Dynamic Client Registration、RFC 7591）。
// redirectURI は、このサインインで受けるループバックの URI。
func Register(ctx context.Context, c *http.Client, as AuthServer, redirectURI, scope string) (Client, error) {
	if as.RegistrationEndpoint == "" {
		return Client{}, fmt.Errorf("the authorization server %s offers neither Client ID Metadata Documents nor dynamic client registration; %s", as.Issuer, cimdHint)
	}
	if err := SafeURL(as.RegistrationEndpoint); err != nil {
		return Client{}, err
	}
	meta := map[string]any{
		"client_name":                "moatly",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}
	if scope != "" {
		meta["scope"] = scope
	}
	body, _ := json.Marshal(meta)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, as.RegistrationEndpoint, bytes.NewReader(body))
	if err != nil {
		return Client{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	var cl Client
	if err := doJSON(c, req, &cl); err != nil {
		var oe *OAuthError
		if errors.As(err, &oe) {
			return Client{}, fmt.Errorf("registering moatly with the authorization server failed: %w; %s", err, cimdHint)
		}
		return Client{}, fmt.Errorf("registering moatly with the authorization server failed: %w", err)
	}
	if cl.ID == "" {
		return Client{}, errors.New("the authorization server registered moatly without a client_id")
	}
	cl.Kind = ClientDCR
	return cl, nil
}

// doJSON は、req を送り、2xx の JSON の応答を v に読む。2xx でなければ OAuth のエラー（error・error_description）を返す。
func doJSON(c *http.Client, req *http.Request, v any) error {
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxDoc))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		_ = json.Unmarshal(b, &e)
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if e.Error != "" {
			msg += ": " + e.Error
		}
		if e.Description != "" {
			msg += " (" + e.Description + ")"
		}
		return &OAuthError{Status: resp.StatusCode, Code: e.Error, msg: msg}
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("the answer is not valid JSON: %w", err)
	}
	return nil
}

// OAuthError は、認可サーバーが断ったこと（Code は error の値。invalid_grant など）。
type OAuthError struct {
	Status int
	Code   string
	msg    string
}

func (e *OAuthError) Error() string { return e.msg }

// ClientMetadataURL は、moatly の Client ID Metadata Document の URL（CIMD のときの client_id）。
// 文書はリポジトリの GitHub Pages に置く（公開の client。秘密なし。戻り先は http://127.0.0.1/callback でポートを書かない）。
const ClientMetadataURL = "https://tsubasaxzzz.github.io/moatly/oauth/client-metadata.json"

// クライアントの種類（Client.Kind）。
const (
	ClientCIMD = "cimd" // Client ID Metadata Document（登録しない。client_id は ClientMetadataURL）
	ClientDCR  = "dcr"  // Dynamic Client Registration（サインインのたびのポートで登録したもの）
)

// cimdHint は、登録を断られたときに足す案内（CIMD なら登録は要らない）。
const cimdHint = "if the authorization server supports Client ID Metadata Documents, ask its administrator to allow moatly's client ID (" +
	ClientMetadataURL + ", domain tsubasaxzzz.github.io)"
