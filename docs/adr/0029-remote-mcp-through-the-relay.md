# 0029. Remote MCP servers go through the split relay; tokens stay on the relay

- Status: Accepted
- Date: 2026-12-07

## Context

Agents become more useful with MCP servers: documentation search, ticket systems, internal tools. Many of these run outside the machine and speak Streamable HTTP. They come in three kinds: no sign-in, a fixed token (an API key or a personal access token), and OAuth.

The agent's container has no route out ([0004](0004-internal-network-with-no-route-out.md)), and secrets never enter it ([0012](0012-secrets-stay-out-of-the-agent.md)). An MCP server is also a way out for data, so it needs the same care as the LLM. If moatly put a token into the agent's configuration, the agent could read it and send it anywhere it can reach. If the agent ran an OAuth flow inside the sandbox, the refresh token would end up there too.

The LLM already goes through a relay split in two ([0009](0009-split-the-llm-relay-in-two.md)), and the relay reads the API key from a folder mount on every request ([0014](0014-api-key-in-a-folder-mount.md)).

## Decision

- **One way to an MCP server: the relay.** Every remote MCP server, with or without a token, goes through a relay split in two, like the LLM. It is not added to a profile's `egress`. The relay image is the same as the LLM relay's (`containers/llm`); `LLM_ROLE=mcp` selects the MCP back part. There is no second implementation of the front part or of the socket. (Since [0035](0035-one-service-relay-with-rules-in-code.md), the back part is `LLM_ROLE=service` with `SVC_KIND=mcp`, and its rules are a table in the relay's code.)
- **One relay per MCP URL.** The front part is `moatly-mcp-<hash>`, the back part is `moatly-mcpup-<hash>`, and they are joined by the volume `moatly-mcpsock-<hash>`. `<hash>` is the first 12 hex digits of the SHA-256 of the URL as written. (Since [0035](0035-one-service-relay-with-rules-in-code.md), the relays are `moatly-svc-<hash>`, `moatly-svcup-<hash>` and `moatly-svcsock-<hash>`, and `<hash>` also covers the kind; the token folder keeps the hash of the URL.)
  - The front part sits on the agent's internal network, has no route out and holds no token. It only forwards bytes to the socket.
  - The back part sits where it can reach the server (as the LLM's back part does) and listens only on the socket.
- **What the back part lets through.** Only `POST`, `GET` and `DELETE` on the path of the configured URL (the methods of Streamable HTTP). Other paths and methods are refused. The request always goes to the configured host, whatever host the agent names. Only the headers Streamable HTTP needs are sent upstream (`Content-Type`, `Accept`, `Mcp-Session-Id`, `Mcp-Protocol-Version`, `Last-Event-Id`); the agent's `Authorization` and cookies are dropped. Server-sent events are streamed as they arrive.
- **Tokens.** A token is saved per URL in `<data>/mcp/<hash>/token` (folder 0700, file 0600). Only `<data>/mcp/<hash>/` is mounted, read-only, into that URL's back part. The back part reads the file on every request (as in [0014](0014-api-key-in-a-folder-mount.md)) and sends it as `Authorization: Bearer`. Without the file it sends no token. If the URL in the settings changes, the old token is not used, because it belongs to the old URL.
- **A 401 from the server does not reach the agent as a 401.** The back part answers `502` with a message that tells the person to run `moatly mcp login <name>`, and drops `WWW-Authenticate` (and `Set-Cookie`). The agent never starts a sign-in inside the sandbox.
- **Approval.** A person adds a server with `moatly mcp add <name> <url> [-p <profile>]` and saves a token with `moatly mcp login <name> --token`, at a terminal. That is the approval; there is no separate `remote_approved` for MCP. `moatly mcp add` and `moatly mcp login` refuse to run without a terminal. A server can be written in the settings file (`mcp:`, used by every start) or in a profile (`mcp:`, used when the profile is enabled). Settings in the work folder cannot add one ([0017](0017-only-the-user-widens-the-sandbox.md)).
- **Names** use `a-z`, `0-9` and `-`. If the same name is defined in two places that are both in effect (the settings file and a profile, or two profiles), moatly does not start and says where. A URL outside this machine must use `https`.
- **Showing what is in use.** `moatly mcp list` shows every server written in the settings file and in profiles, where it is written and whether a token is saved. `moatly config` and `moatly doctor` show the servers used in every run; `moatly doctor` gains a ninth check, `mcp`, which fails when a token file is not a private regular file. None of them read the token.
- **The internal network depends on the MCP servers.** The MCP relays join the hash of the destination set ([0006](0006-one-network-and-proxy-per-destination-set.md)), so an agent started without a server cannot reach the relay of another start that has it.
- **OAuth comes later.** The token file is also the path for OAuth: moatly on the host will sign in, write the access token to the same file and renew it. The refresh token will not enter any container. This decision only builds the path; `moatly mcp login <name>` without `--token` says that OAuth is not available yet.

## Consequences

- An MCP server is used the same way with or without a token, and no token or sign-in ever reaches the agent.
- A new token takes effect on the next request; nothing is recreated.
- Each MCP URL adds two containers and a volume while an agent that uses it runs. They are removed with the rest when the agent exits, or by `moatly down`.
- MCP servers that run inside the sandbox (stdio) are not covered by this decision.
- Servers that need other headers, or other paths on the same host (for example OAuth discovery), do not work through the relay until moatly handles them.

## Alternatives considered

- **Add the server's host to a profile's `egress`.** The agent would then reach the whole host through the proxy, and a token would have to be in the agent's configuration.
- **A separate relay image for MCP.** It would repeat the front part, the socket handling and the hardening of the LLM relay.
- **Pass the 401 through.** The agent would try to sign in inside the sandbox, and the tokens it got would stay there.
