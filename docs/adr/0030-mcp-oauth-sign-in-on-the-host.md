# 0030. MCP servers that use OAuth: a person signs in on the host, and moatly on the host renews the token

- Status: Accepted
- Date: 2026-12-07

## Context

Some remote MCP servers need an OAuth sign-in (the Authorization part of the MCP specification). [0029](0029-remote-mcp-through-the-relay.md) built the path for their tokens: the back relay of each MCP URL reads `<data>/mcp/<hash>/token` on every request and sends it as a Bearer token, and a 401 from the server never reaches the agent. It left the sign-in itself for later.

An OAuth sign-in produces two secrets: a short-lived access token and a refresh token that can make new access tokens for a long time. The refresh token is the more dangerous one. Secrets never enter the agent's container ([0012](0012-secrets-stay-out-of-the-agent.md)), and an agent must not start a sign-in inside the sandbox, where the tokens it got would stay.

On macOS with a Podman machine, a file replaced by a rename can look missing inside the VM for a few seconds ([0014](0014-api-key-in-a-folder-mount.md)). A file rewritten in place does not disappear; at worst the VM shows the old contents for a while.

## Decision

- **A person signs in, in a browser, on the host.** `moatly mcp login <name>` (without `--token`) signs in with the authorization code flow and PKCE (`S256`). `moatly mcp add` checks the server right after adding it: if the server answers 401 with a `resource_metadata` in `WWW-Authenticate`, it goes on to the same sign-in; if it answers 401 without one, it tells the person to save a token with `--token`. Both commands refuse to run without a terminal, as in [0029](0029-remote-mcp-through-the-relay.md). The sign-in is the approval; the tokens belong to the URL.
- **Discovery follows the MCP specification.** moatly reads the Protected Resource Metadata (RFC 9728) from the URL in `resource_metadata`, or from the well-known URLs (with the path, then the root). It refuses metadata whose `resource` does not cover the MCP URL. It reads the authorization server's metadata from the well-known URLs in the order the specification gives (OAuth, then OpenID Connect; with the issuer's path inserted, then appended), checks that the `issuer` matches, and refuses a server that does not list `S256` in `code_challenge_methods_supported`. The scope is the one in the 401, or else all of `scopes_supported`, or none. Every URL used for the sign-in must be `https`, or `http` on this machine.
- **Client registration: Client ID Metadata Documents first, Dynamic Client Registration as the fallback** (the order the MCP specification recommends).
  - If the authorization server's metadata has `client_id_metadata_document_supported: true`, moatly does not register. Its `client_id` is the fixed URL `https://tsubasaxzzz.github.io/moatly/oauth/client-metadata.json`, built into moatly. The document there says: `client_name` `moatly`, `redirect_uris` `["http://127.0.0.1/callback"]` (no port: a loopback redirect, RFC 8252, so the server accepts any port), the grant types `authorization_code` and `refresh_token`, and `token_endpoint_auth_method` `none` (a public client, no secret). The document is served by the moatly repository's GitHub Pages, so only people who can write to that repository can change it. The authorization server fetches it; moatly does not.
  - Otherwise moatly registers itself with Dynamic Client Registration (RFC 7591) as a public client with the redirect URI of this sign-in. The next sign-in tries the same port and reuses the client if it gets the port; otherwise it registers again.
  - If registration is refused (for example 403 when the server allows only Client ID Metadata Documents from domains it trusts), the error says so and suggests asking the server's administrator to allow moatly's client ID (domain `tsubasaxzzz.github.io`).
  - The kind of client (`cimd` or `dcr`) and its `client_id` are saved with the sign-in, and every refresh uses the same `client_id`.
- **The redirect comes to `127.0.0.1`.** A temporary server listens on `127.0.0.1` (a fixed port from the last sign-in, or any free port) at `/callback`. It ignores any request whose `state` does not match and keeps waiting. It gives up after 5 minutes. moatly prints the sign-in URL and also opens it in the default browser.
- **`resource` (RFC 8707)** is sent in the authorization request, the code exchange and every refresh. Its value is the `resource` from the Protected Resource Metadata.
- **Where the tokens live.**
  - The refresh token, the client and the token endpoint are saved in `<data>/mcp-oauth/<hash>/state.json` (folders 0700, file 0600). This folder is **not mounted into any container**. It is outside `<data>/mcp/<hash>/`, which is the only folder mounted into the back relay.
  - The access token, and nothing else, is written to `<data>/mcp/<hash>/token` (0600), the file the back relay already reads ([0029](0029-remote-mcp-through-the-relay.md)).
  - `<data>/mcp-oauth/<hash>/status.json` (0600) holds only the time the access token was received, its expiry and whether a refresh token exists. `moatly mcp list` and `moatly doctor` read this file and never open `state.json`.
- **moatly on the host renews the access token.** Before it starts the relays, and every 5 seconds while the agent runs, each running moatly checks the access tokens it uses. When half of an access token's lifetime has passed, it uses the refresh token to get a new one. A new refresh token from the server replaces the old one; if the server sends none, the old one is kept. The new refresh token is saved before the new access token is written. An access token without an expiry is not renewed.
- **Only one moatly renews at a time.** Renewal takes an exclusive `flock` on `<data>/mcp-oauth/<hash>/lock`, then reads the state again and renews only if it is still due. Another moatly that was waiting finds a fresh token and does nothing. This matters when the server replaces the refresh token on every use and refuses the old one.
- **The access token file is rewritten in place,** not replaced: moatly opens it without following links, writes the new token from the start and then cuts the file to its length. Through the Podman machine on macOS, the relay may see the old token for a few seconds; because renewal happens at half the lifetime, the old token still works then. A replaced file could look missing instead, and the relay would send no token. `state.json` and `status.json` are replaced (through a temporary file and a rename): no container sees them.
- **When renewal fails,** moatly keeps running and warns once on its standard error: `warning: could not renew the sign-in for the MCP server <name>: ...` and `next: a person runs moatly mcp login <name>`. If the server refuses the refresh token (`invalid_grant` and similar), moatly stops trying for that run. The relay then turns the server's 401 into the 502 that tells a person to run `moatly mcp login <name>`, as before.
- **Switching kinds.** `moatly mcp login <name> --token` removes the sign-in (`<data>/mcp-oauth/<hash>/`), so moatly does not overwrite the fixed token. A new sign-in overwrites a fixed token. `moatly mcp remove <name>` removes both, unless another name uses the same URL.
- **Showing the state.** `moatly mcp list` shows `oauth (access token expires in 9m)`, `oauth (access token expired; moatly renews it at the next start)` or `oauth (sign-in expired; run moatly mcp login <name>)`. `moatly doctor`'s `mcp` check shows the same and fails, for a person to act, when `state.json` is not a private regular file or the sign-in has expired with no refresh token.

## Consequences

- An MCP server that uses OAuth works without any token or sign-in reaching the agent, and without any change to the relay.
- The refresh token never leaves the host's own files; the back relay sees only an access token, which expires.
- Renewal needs a running moatly. If none runs, the next start renews the token before the relays start.
- Each sign-in may register a new client with the authorization server when the old port is taken.
- An authorization server that allows Client ID Metadata Documents only from some domains must allow `tsubasaxzzz.github.io`. Anyone can claim the redirect `http://127.0.0.1/callback`, so such a server should show the redirect host on its consent page (the MCP specification asks it to).
- If the document's URL stops being served, servers that use Client ID Metadata Documents refuse new sign-ins until it is back.
- A relay request that falls on the moment of the rewrite may read a mix of the old and new token and get a 502 once.

## Alternatives considered

- **Sign in inside the sandbox.** The agent would hold the refresh token.
- **Give the relay the refresh token and let it renew.** The relay would hold a long-lived secret, and every relay would need the client and the lock.
- **Renew in a separate daemon.** It would have to run even when no agent runs, and be installed and stopped. moatly already runs whenever an agent uses the token.
- **Replace the access token file by a rename.** Through the Podman machine on macOS, the relay would send requests with no token for a few seconds after each renewal.
- **Dynamic Client Registration only.** Some servers close registration and accept only Client ID Metadata Documents from trusted domains.
- **A client ID set by the user in the settings.** One more setting to explain, for little gain while moatly's own document is enough.
