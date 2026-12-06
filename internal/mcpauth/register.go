package mcpauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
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
func Register(ctx context.Context, c *http.Client, as *oauthex.AuthServerMeta, redirectURI, scope string) (Client, error) {
	if as.RegistrationEndpoint == "" {
		return Client{}, fmt.Errorf("the authorization server %s offers neither Client ID Metadata Documents nor dynamic client registration; %s", as.Issuer, cimdHint)
	}
	if err := SafeURL(as.RegistrationEndpoint); err != nil {
		return Client{}, err
	}
	meta := &oauthex.ClientRegistrationMetadata{
		ClientName:              "moatly",
		RedirectURIs:            []string{redirectURI},
		GrantTypes:              []string{"authorization_code", "refresh_token"},
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "none",
		Scope:                   scope,
	}
	got, err := oauthex.RegisterClient(ctx, as.RegistrationEndpoint, meta, c)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) { // 届かなかった（断られたのではない）
			return Client{}, fmt.Errorf("registering moatly with the authorization server failed: %w", err)
		}
		return Client{}, fmt.Errorf("registering moatly with the authorization server failed: %w; %s", err, cimdHint)
	}
	return Client{ID: got.ClientID, Secret: got.ClientSecret, AuthMethod: got.TokenEndpointAuthMethod, Kind: ClientDCR}, nil
}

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
