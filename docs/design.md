# moatly design

moatly runs an AI agent in a container with no route out: the only ways out are the LLM and the destinations the user allows.

This document explains the design decisions behind moatly and the reasons for them.
For installation and usage, see [README.md](../README.md). For contribution rules, see [AGENTS.md](../AGENTS.md).
The history of each decision, with the alternatives considered, is in [docs/adr/](adr/README.md).

## Goals and threat model

moatly is for people who want an AI agent to work on data that must stay on their machine: logs, support bundles, customer files.

The agent is **untrusted**. It reads the data, and the data may contain instructions written to steer it (prompt injection).
So moatly does not rely on the agent behaving well. It relies on what the agent cannot do:

| Goal | What it means |
|---|---|
| Data goes out only through the ways out the user allows | The agent has no route out. It reaches only the LLM relay and, if the user enables a profile, an allow-listed proxy. What the agent sends there is not inspected, so the user decides which of them to trust with the data. |
| The agent touches only the work folder | The agent sees only the current folder, read-only by default. It runs without root, without capabilities, on a read-only image. With `--rw` it can change files that later run on the host, such as a `Makefile`; `.git` stays read-only. With `--out <folder>` it can write to that folder at `/out` while `/work` stays read-only. |
| Secrets are kept out of the agent's container | API keys are not put in the agent's container, as a variable or as a file. Only the relay that needs a key holds it. |

Design rules that follow from this:

- **moatly decides the sandbox.** The networks, permissions and mounts are built by moatly itself. Agent definitions, profiles and anything inside the work folder cannot widen them.
- **The default reaches nothing.** With no profile enabled, the agent can reach the LLM relay and nothing else.
- **Only the user widens the sandbox**, and only from their own settings folder or the command line.
- **Allow-lists, not deny-lists.** Network names, egress destinations, LLM API paths and capabilities are checked against what is allowed, so anything new is refused by default.
- **moatly builds on container runtimes that are already trusted.** It does not build its own isolation layer (its own VM or OS sandbox).

Out of scope: what moatly does not protect against is listed in [README.md](../README.md#what-moatly-does-not-protect-against), such as what the agent sends to a destination the user has allowed, files changed with `--rw`, and holes in the runtime or the kernel. The limits of how the sandbox is built are under [Known limits](#known-limits).

## Network layout

Each LLM gets its own relay, a front container `moatly-llm-<llm>` and a back container
`moatly-llmup-<llm>` (see [Front and back relay](#front-and-back-relay)). `<llm>` is the first 12 hex digits of the
SHA-256 of what decides where the relay sends requests and what it sends: the mode, the
upstream, the `Host` header, the path prefix and the model, joined by newlines. The API key is
not part of it.

Each set of destinations and relay gets its own internal network and its own proxy. The set
is the enabled profiles' `egress` entries, lowercased, sorted and de-duplicated, followed by
the line `relay=<llm>`; `<hash>` is the first 12 hex digits of the SHA-256 of these lines
joined by newlines. Two launches with the same destinations and LLM share a network and a
proxy, even if the profiles have different names. No profile is a set of its own. Because
the relay is part of the set, exactly one relay is attached to each internal network, and the
alias `moatly-llm` on that network always means that relay.

```
  current folder ---> /work (read-only; --rw to write)
  --out folder   ---> /out  (writable; only with --out)
                        |
 +----------------------v-------------------------------------------+
 | moatly-internal-<hash A>  (no route out, no external DNS)       |
 |                                                                  |
 |   moatly-agent-<random>                                         |
 |     |      |                                                     |
 |     |      +-----------------------------+                       |
 |     v                                    v                       |
 |   moatly-llm-<llm>            moatly-proxy-<hash A>            |
 |   (front relay,                (alias moatly-proxy here)        |
 |    alias moatly-llm here)               |                       |
 +-----|------------------------------------|-----------------------+
       |                                    |
       |  moatly-internal-<hash B> (other destinations, same LLM)
       |  has the same shape, with its own agents and
       |  moatly-proxy-<hash B>; moatly-llm-<llm> is attached to it too.
       |  A launch with another LLM gets moatly-llm-<llm 2> and its own
       |  internal network; it never touches moatly-llm-<llm>.
       |                                    |
       | unix socket in the volume          |
       | moatly-llmsock-<llm>              |
       v                                    |
   moatly-llmup-<llm> (back relay)         |
       |                                    |
       | moatly-egress, or its own pasta   | moatly-egress
       v                                    v
   the LLM                              host:443 destinations
                                        of set A's profiles
```

| Piece | Role | Why |
|---|---|---|
| `moatly-internal-<hash>` | An internal network (created with `--internal`), one per set of destinations. The agent is attached only to the network of its own set. | No route to the outside and no external DNS, so the agent cannot connect to anything by IP address or leak data through name lookups. Agents with other destinations are on other networks, so they cannot reach each other or each other's proxy. |
| `moatly-proxy-<hash>` | A tinyproxy that accepts `CONNECT` only to `host:443` entries in its allow-list, one per set. On its own internal network it also answers to the alias `moatly-proxy`, so the agent's `HTTP_PROXY` is the same for every set. | The allow-list is the set's destinations. It is empty for no profile (deny all). Plain HTTP is refused even for allowed hosts, because entries are matched as `host:443`. Starting a launch with other profiles never changes a running proxy. |
| `moatly-llm-<llm>` | The front relay. One per LLM, attached only to the internal networks whose sets use it, with the alias `moatly-llm` there. It passes each connection, unread, to the back relay through a unix socket. | It has no route out, no API key and no upstream settings, so the only container the agent can reach on the LLM's side cannot send anything anywhere by itself. |
| `moatly-llmup-<llm>` | The back relay to the LLM, written in Go with only the standard library (the same image as the front relay). One per LLM. It listens only on a unix socket in the volume `moatly-llmsock-<llm>` and is on no internal network. | Lets through only the inference APIs (`/v1/models`, `/v1/chat/completions`, and for Ollama `/api/version`, `/api/tags`, `/api/show`, `/api/chat`), each with only its HTTP method. Everything else gets 403. The agent cannot pull, push, create or delete models, and cannot use the relay as a general proxy, so it cannot use it to reach another set's proxy either. It reads the request body (see [LLM relay](#llm-relay)): the model is fixed, and requests that would make the LLM server fetch something from outside get 400. A launch with other LLM settings gets another relay, so it never changes where running agents send their data. |
| `moatly-egress` | A normal network. Only the proxies and the back LLM relays are attached to it (except a back relay on its own pasta network, see below). | The relays are the only way out, and each one lets through a narrow set of requests. |

Further decisions:

- **moatly attaches containers only to networks whose names start with `moatly-`.** The runtime's special network names (`host`, `bridge`, `container:…`) cannot be passed, so nothing can join a network that reaches outside the sandbox. moatly also refuses to run without a network, which would otherwise attach the container to the runtime's default network. The one exception is fixed in the code, not taken from settings: with a local rootless Podman and an LLM on this machine, the back LLM relay runs on `pasta:--map-host-loopback,169.254.1.2` (see [Front and back relay](#front-and-back-relay)).
- **If an `moatly-internal-<hash>` network exists but is not internal, moatly stops** and tells the user how to remove it. A network with that name and a route out would break the sandbox without any visible sign.
- **Each proxy accepts connections only from the subnet of its own internal network.** The subnet is read from the runtime at start, because each machine assigns it differently.
- **The proxy keeps the profile names and destinations as labels.** `moatly down` shows them; nothing decides on them.
- **What is no longer used is removed.** When the agent exits (normally, with Ctrl-C or with SIGTERM), moatly removes its own set's proxy and network if no other running agent uses them, each front LLM relay none of whose internal networks is in use (with its back relay and socket volume, which follow the front relay), and `moatly-egress` when nothing uses it at all. A failure here prints one warning line and does not change the agent's exit code. `moatly down` does the same for every set, and also removes what a killed or crashed launch left behind; `--dry-run` only lists. Conversation history and settings are never removed. Images are handled separately (see "Images and pinned binaries"). The earlier `moatly-internal`, `moatly-proxy` and `moatly-llm` (without a hash) are not used by new launches; moatly removes them when no agent uses them.
- **Creating and removing are serialized by a lock file** in the data folder. Each running launch also holds a lease file there (with `flock`) from before its networks are created until its agent exits, so a cleanup never removes a set that another launch is just starting. A cleanup checks again, inside the lock, that a set is unused before it removes anything. The operating system releases the lease of a killed process, so its set is no longer protected once its agent is gone.
- **An agent whose moatly is gone is stopped.** If moatly itself is killed (`kill -9`), its agent container can keep running with nobody attached, and it would keep its set "in use" forever. Each agent container therefore carries two labels: the name of its launch's lease, and an ID of the data folder the lease lives in (the first 12 hex digits of the SHA-256 of the folder's absolute path). Leases live in each data folder, so an moatly can only tell whether an agent's lease is alive if the agent comes from its own data folder. An agent from the same data folder whose lease has no live holder (the file is gone, or its `flock` can be taken) is orphaned: moatly stops it (`rm -f`) and then cleans up its set as usual. This happens when an agent exits, in `moatly down`, and when a new launch starts, before it creates anything. `--dry-run` lists orphans without stopping them. An agent with a live lease is never stopped. An agent from another data folder (another `XDG_DATA_HOME`, such as the one the integration tests use) and an agent without these labels (started by an earlier version) are not assumed to be orphaned. Whether a proxy or network is in use is still decided by the agent containers connected to it, whichever data folder they come from.
- **moatly runs the runtime as a child process** instead of replacing itself with it, so that it can clean up after the agent exits. It passes Ctrl-C, SIGTERM and SIGHUP on to the runtime and exits with the agent's exit code.
- **Proxy environment variables are always set explicitly.** The ten proxy variables (`HTTP_PROXY`, `https_proxy`, and so on) are passed to every container, empty unless moatly sets them. Container runtimes can copy proxy settings from the host into containers, and a proxy URL can contain credentials. Setting them explicitly keeps both the host's proxy and its credentials out.
- **A local LLM is reached through the host name the runtime provides** (such as `host.containers.internal`). Only the back LLM relays use that name. The agent cannot reach the host directly.
- **Ollama or OpenAI-compatible is detected from the host.** moatly asks `<llm url>/api/version` with a 3-second timeout. If it answers with a version, moatly treats the LLM as Ollama; if it answers otherwise, as an OpenAI-compatible API. If the URL cannot be reached, moatly does not start: guessing "OpenAI-compatible" would only move the failure into the agent, where it is harder to understand.

### LLM outside this machine

An LLM that is not on `localhost`, `127.0.0.1` or `::1` receives the user's data. moatly does not resolve names to decide this, so a name such as `localhost.example.com` counts as outside.
moatly refuses to start with such an LLM unless `llm.remote_approved` in the settings file is exactly the same URL as `llm.url`.
The approval cannot be set with an environment variable, so pointing `MOATLY_LLM_URL` at an outside server is not enough to send data there.
The host of `llm.url` must be a DNS name or an IP address, and its path may contain only letters, digits and `/ . _ ~ -`, so that it reaches the relay's settings unchanged.

### Front and back relay

The relay is split into two containers of the same image, chosen with `LLM_ROLE`:

- **The front relay** listens on `:11434` on the internal networks and copies each connection to the unix socket `/run/moatly-llm/llm.sock`, without reading it. It has no upstream settings, no key and no route out. If the socket is not there yet (the back relay is still starting), it retries for up to 10 seconds, then closes the connection.
- **The back relay** does everything described in [LLM relay](#llm-relay), and listens only on that socket. It opens no TCP port, so it is not reachable on any network, and is on no internal network.

The socket lives in a named volume, `moatly-llmsock-<llm>`, mounted writable in the back relay and read-only in the front relay (connecting to a socket does not need a writable mount). A named volume is used rather than a host folder because a unix socket does not work across the folder sharing of the macOS VMs. Both relays run as root inside their containers with no capabilities, so the socket's owner is the same user in both, and rootless Podman needs no `keep-id`. On Fedora with SELinux enforcing, the volume gets the shared container label and the two containers, which have different MCS categories, can connect (checked on Fedora 45, rootless Podman 6.1.3).

The split exists so that the back relay can run on a network that reaches the LLM, while the agent's side stays the same everywhere. Only that network differs, and it is chosen in one place in the code:

| Runtime | Back relay's network | How it reaches an LLM on this machine |
|---|---|---|
| Podman machine on macOS (rootful) | `moatly-egress` | `host.containers.internal` reaches the Mac's `127.0.0.1` |
| Docker Desktop on macOS | `moatly-egress` (with `host-gateway`) | `host.docker.internal` reaches the Mac's `127.0.0.1` |
| Rootless Podman on Linux, LLM on this machine | Its own `pasta` with `--map-host-loopback 169.254.1.2` | `host.containers.internal` is `169.254.1.2`, which pasta maps to the host's `127.0.0.1` |
| Rootless Podman on Linux, LLM outside | `moatly-egress` | (not needed) |
| Rootful Podman on Linux | `moatly-egress` | Not reached: the bridge reaches the host's network address, not its loopback. Known limit |
| Docker on Linux (not supported) | `moatly-egress` | Not reached. Docker has no per-container pasta, so the only way would be `--network host`, which is rejected below |

On rootless Podman, a bridge network such as `moatly-egress` goes through one network namespace per user (the rootless-netns), whose pasta does not map the host's loopback, so a relay there cannot reach an Ollama that listens on `127.0.0.1` (Ollama's default on Linux). Other ways were rejected:

- Adding `--map-host-loopback` to the rootless-netns would affect every container of the user, and whether it applies depends on which container starts it first.
- `--network host` also reaches the host's loopback, but gives the back relay the host's whole network: it can see the host's abstract unix sockets and listen on the host's ports. Its own pasta gives neither. With either, the back relay reaches every service on the host's `127.0.0.1`; the agent does not, since it reaches only the front relay and every request goes through the back relay's checks.
- Asking the user to make Ollama listen on another address and close it with a firewall moves the work, and the risk of getting it wrong, to the user.

### LLM relay

The back relay (`containers/llm/`) is a small Go program that uses only the standard library. It looks at what the agent sends, never at what the LLM answers.

- **Paths and methods.** Only the inference APIs listed in [Network layout](#network-layout) pass, each with its own method. Everything else gets 403. The query string is not forwarded.
- **The model is fixed.** In `/v1/chat/completions`, `/api/chat` and `/api/show`, the relay sets `model` (and `name` in `/api/show`) to `llm.model`. It replaces the value instead of refusing the request, so an agent that sends another name for the same model keeps working. A body that is not one JSON object gets 400. Numbers are passed through as written.
- **The LLM server is not asked to fetch anything.** Some LLM servers fetch URLs that a request names, which would be a way out. In `/v1/chat/completions` and `/api/chat` the relay refuses with 400:

  | Refused | Why |
  |---|---|
  | `image_url` whose `url` does not start with `data:` | The server would download the image from that URL. A `data:` URL carries the image itself. |
  | Content parts other than `text`, `image_url`, `input_audio` and `refusal` (such as `file`) | `file` can name an uploaded file or a URL; unknown part types are refused rather than guessed. |
  | `web_search_options`, `plugins` | They make the server search or browse the web. |
  | `models` | A list of fallback models would bypass the fixed model. |
  | `tools` whose `type` is not `function` | Server-side tools (web search, file search, remote tools) run on the server. Function tools are run by the agent, inside the sandbox. |

  Ollama's `images` (base64 data) pass. Text that merely contains a URL passes: the server does not fetch it.
- **The body is limited to 50 MB** (413 above that), enough for images sent as `data:` URLs.
- **Headers.** The relay forwards only `Content-Type` and `Accept` from the agent, sets the `Host` header of the upstream, asks for an uncompressed answer, and adds `Authorization: Bearer <key>` when a key file exists (see [Secrets](#secrets)).
- **Streaming answers are passed on as they arrive**, not collected first.
- **An `https` upstream must present a certificate that the CA list of the relay's image trusts**; otherwise the request fails with 502. A person can change this in the settings file, in one of two ways ([ADR 0032](adr/0032-llm-tls-private-ca-or-self-signed.md)); the back relay, the start-up check and `moatly doctor` always check the same way:
  - `llm.ca_file`: a PEM file of CA certificates that are trusted in addition to that list, so the check stays on. moatly reads the file at start, copies it to `<data dir>/llm-ca/<SHA-256 of the content>/ca.pem`, and mounts that folder read-only into the back relay only (`LLM_CA_FILE`). The SHA-256 of the content is part of the relay's hash, so a changed file means a new relay.
  - `llm.insecure_skip_verify: true`: no check at all (`LLM_INSECURE_SKIP_VERIFY=1`). It is part of the relay's hash, and moatly, the relay and `moatly doctor` all warn about it. The two settings cannot be written together.
- **The log** has one line per request: the method, the path, the status code and, for a refused request, the reason. It never contains a body or the key.
- **The image is built in two stages**: a pinned `golang` image compiles the program, and the result is copied onto a pinned distroless base that has the CA certificates and no shell.

### MCP servers outside the sandbox

Remote MCP servers (Streamable HTTP) go through the same split relay as the LLM ([ADR 0029](adr/0029-remote-mcp-through-the-relay.md)). There is one way to an MCP server, whether it needs a token or not: the server is never added to a profile's `egress`.

- **Settings.** `mcp: {<name>: {url: <url>}}` in the settings file (every run) or in a profile (when it is enabled). `moatly mcp add <name> <url> [-p <profile>]` writes it, keeping the rest of the file and its comments, and refuses to run without a terminal: a person adding the server at a terminal is the approval, so there is no `remote_approved` for MCP. A name uses `a-z`, `0-9` and `-`; `developer` is refused because goose's built-in extension has that name. The URL has the same form as `llm.url`, and a URL outside this machine must use `https`. A name defined in two places that are both in effect stops the run, and the error names both places.
- **Relays.** MCP servers and OpenTelemetry share one kind of back relay, `LLM_ROLE=service`, with the kind in `SVC_KIND` (`mcp` here) ([ADR 0035](adr/0035-one-service-relay-with-rules-in-code.md)). What it lets through is a table in the relay's code (`policies` in `containers/llm/service.go`), one entry per kind; moatly passes only the kind, the destination, the path of the URL and the name (`SVC_NAME`, `SVC_UPSTREAM`, `SVC_HOST_HEADER`, `SVC_PATH`), so it cannot widen the rules. For each MCP URL, `<hash>` is the first 12 hex digits of the SHA-256 of `mcp` and the URL as written, one per line. The front relay `moatly-svc-<hash>` is the LLM front relay (`LLM_ROLE=front`) on the agent's internal network, reached under its own name. The back relay `moatly-svcup-<hash>` runs on the same network as an LLM back relay for that kind of URL (see the table above), and the two are joined by the volume `moatly-svcsock-<hash>`. The relays' hashes are part of the destination-set hash (a line `svc=<hash>` each, sorted), so an agent started without a server is on another internal network and cannot reach its relay. The token folder is named by the SHA-256 of the URL alone, as before.
- **What the back relay lets through.** Only `POST`, `GET` and `DELETE` on the exact path of the URL, always to the configured host; other paths, methods (including `CONNECT`) and hosts get 403. It forwards only `Content-Type`, `Accept`, `Mcp-Session-Id`, `Mcp-Protocol-Version` and `Last-Event-Id`, sets the `Host` header of the upstream, and asks for an uncompressed answer. The body is streamed, up to 50 MB. Answers, including server-sent events, are passed on as they arrive, without `Set-Cookie` and `WWW-Authenticate`.
- **401.** A 401 from the server is replaced with a 502 whose text tells the person to run `moatly mcp login <name>`. The agent never sees a 401 or a `WWW-Authenticate` header, so it does not try to sign in from inside the sandbox (where the tokens it got would stay).
- **OAuth sign-in** ([ADR 0030](adr/0030-mcp-oauth-sign-in-on-the-host.md)). A person signs in with `moatly mcp login <name>`, or `moatly mcp add` goes on to sign in when the server answers 401 with a `resource_metadata`. Both refuse to run without a terminal. moatly finds the authorization server through the Protected Resource Metadata and the authorization server's metadata, as the MCP specification describes, refuses servers without PKCE `S256`, uses its Client ID Metadata Document (`client_id` `https://tsubasaxzzz.github.io/moatly/oauth/client-metadata.json`, no registration) when the authorization server's metadata has `client_id_metadata_document_supported: true`, and otherwise registers itself with Dynamic Client Registration as a public client (the kind of client is saved, and refreshes use the same `client_id`), opens the sign-in page in the browser and receives the code on `127.0.0.1` (the `state` must match; it gives up after 5 minutes). It sends `resource` (RFC 8707) with the request, the code exchange and every refresh. Every URL used for the sign-in must be `https`, or `http` on this machine. The Protected Resource Metadata (its `resource` must be exactly the MCP URL, or the origin for the metadata at the root), the metadata of the authorization server, the registration and the parsing of `WWW-Authenticate` use the MCP Go SDK's `oauthex` package; PKCE, the code exchange and the refresh use `golang.org/x/oauth2` (ADR 0030 lists what moatly keeps of its own).
- **OAuth tokens.** The refresh token, the client and the token endpoint are kept in `<data dir>/mcp-oauth/<hash>/state.json`, which no container mounts. Only the access token is written to `<data dir>/mcp/<hash>/token`, the file the back relay reads. Before it starts the relays and every 5 seconds while the agent runs, moatly renews an access token once half of its lifetime has passed, under an exclusive `flock` on `<data dir>/mcp-oauth/<hash>/lock`, reading the state again inside the lock so that only one moatly renews (servers may replace the refresh token on every use). The access token file is rewritten in place, not replaced: through the Podman machine on macOS the relay may see the old token for a few seconds, which still works because renewal happens at half the lifetime, while a replaced file could look missing. If renewal fails, moatly warns once and keeps running; the server's 401 then reaches the agent as the 502 that asks a person to run `moatly mcp login <name>`. `moatly mcp list` and `moatly doctor` show the expiry from `status.json`, which holds no secret.
- **The agent's settings.** goose gets one `streamable_http` extension per server, with `uri: http://moatly-svc-<hash>:11434<path>` and empty `headers`. The front relays' names are added to `NO_PROXY`, so the agent connects to them directly, not through the proxy.
- **Cleanup.** The MCP relays and their volumes follow the same rules as the LLM relay: an MCP front relay is kept while an internal network it is on is in use, and its back relay and volume follow it. The names used by v0.4.0 and earlier (`moatly-mcp-*`, `moatly-mcpup-*`, `moatly-mcpsock-*`, `moatly-otel-*`, `moatly-otelup-*`, `moatly-otelsock-*`) are found and removed the same way.

### OpenTelemetry

The agent's OpenTelemetry (goose's spans of LLM calls and tool calls) can be sent to an OTLP/HTTP endpoint, such as a self-hosted Langfuse or a collector, through the same split relay ([ADR 0034](adr/0034-otel-through-the-relay.md)).

- **Settings.** `otel:` in the settings file only: `endpoint` (the OTLP/HTTP base) and `capture_content` (false by default). Only traces are sent. Profiles, flags and environment variables cannot set it; writing it there is the approval. The endpoint follows the rules of an MCP URL (`https` outside this machine). The `headers` and `signals` of v0.4.0 are removed ([ADR 0035](adr/0035-one-service-relay-with-rules-in-code.md)); a settings file that still has them is refused as an unknown field. Without `endpoint`, nothing starts.
- **Relays.** The same back relay as MCP servers, `LLM_ROLE=service` with `SVC_KIND=otel`. `<hash>` is the first 12 hex digits of the SHA-256 of `otel` and the endpoint, one per line. The front relay `moatly-svc-<hash>` is the LLM front relay on the agent's internal network, reached under its own name. The back relay `moatly-svcup-<hash>` runs on the same network as an LLM back relay for that kind of URL, joined by the volume `moatly-svcsock-<hash>`. The relay's hash joins the destination-set hash as a line `svc=<hash>`.
- **What the back relay lets through.** Only `POST` on `/v1/traces`, sent to `<endpoint path>/v1/traces` on the configured host. It forwards only `Content-Type`, `Content-Encoding` and `Accept`, adds the saved `Authorization` as it is saved (`Basic …` or `Bearer …`), and refuses bodies over 16 MiB. A 401 from the endpoint is passed on. `Set-Cookie` and `WWW-Authenticate` are dropped from the answer. Each request is logged with its method, path and status only.
- **The agent's settings.** `OTEL_EXPORTER_OTLP_ENDPOINT=http://moatly-svc-<hash>:11434`, `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`, `OTEL_TRACES_EXPORTER=otlp`, `OTEL_METRICS_EXPORTER=none`, `OTEL_LOGS_EXPORTER=none`, and `OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT=true` only with `capture_content`. These win over the agent definition's `env`. The front relay's name is added to `NO_PROXY`. goose does not read `TRACEPARENT` from the environment, so moatly does not pass it.
- **Cleanup.** The same rules as the MCP relays.

## Container hardening

Every container that moatly starts, including the relays, gets the same arguments. No request can remove them:

| Argument | Why |
|---|---|
| `--cap-drop ALL` | No Linux capabilities. |
| `--security-opt no-new-privileges` | No gaining privileges through setuid programs. |
| `--read-only` and `--tmpfs /tmp` | The image cannot be changed at run time. Tools cannot be installed at run time. `/tmp` is writable. |
| `--pids-limit 512` | A fork bomb in the sandbox cannot stop the host. |
| Explicit proxy variables | See [Network layout](#network-layout). Podman also gets `--http-proxy=false`. |

The agent's container also gets:

- **`--init`.** The agent starts many child processes. Without an init process, the agent would run as PID 1, where some tools (such as GNU `timeout`) do not work and child processes are not reaped.
- **A non-root user** (`agent`, UID 1000) set in the image.
- **A random name** (`moatly-agent-<8 hex digits>`), so two runs in the same folder do not collide.

No container gets a capability back. Both LLM relays run as root inside their containers (so the back relay can read the key file, which belongs to root there, and the front relay can connect to the back relay's socket) with no capabilities, on a read-only image that has no shell.

### Mounts

- **The current folder is mounted at `/work`, read-only by default.** `--rw` (or `workdir: rw` in the settings file) makes it writable.
- **With `--rw`, the `.git` at the top of the work folder is mounted read-only on top of `/work/.git`** (a folder, or the `gitdir:` file of a git worktree), after the `/work` mount. Changes to `.git/hooks` and `.git/config` do not show in `git diff` and run on the host as soon as the person types `git status`. If `.git` is a symbolic link, moatly does not start with `--rw`. A `.git` further down, or one the agent creates, is not covered (see [0031](adr/0031-git-read-only-with-rw.md)).
- **`--out <folder>` mounts that folder writable at `/out`**, so the agent can keep its results while `/work` stays read-only ([0033](adr/0033-out-folder-for-results.md)). The folder must already exist (moatly does not create it), is resolved through symbolic links, and is refused for the same reasons as the work folder (the home folder, `/`, above the home folder, moatly's own folders). It must not be, be inside or contain the work folder, which would make the data writable. A `.git` at its top is mounted read-only on top of `/out/.git`, as with `--rw`. It is a command-line flag only.
- **moatly refuses to start in your home folder, in `/`, or in any folder above your home.** Mounting those would show `~/.ssh` and other secrets to the agent. There is no option to override this; run moatly in a project folder.
- **moatly refuses a work folder that is, is inside, or contains its own folders:** the settings folder (`~/.config/moatly`, or the folder of `XDG_CONFIG_HOME` or `MOATLY_CONFIG`) and the data folder (`~/.local/share/moatly`, or under `XDG_DATA_HOME`). The agent could read the API key there, and with `--rw` rewrite the settings to widen the next run. Both are compared by their real paths.
- **Paths are resolved through symbolic links before planning**, so a link cannot point the mount at a broader or different folder.
- **Some sources and targets are always refused:** `/`, runtime sockets (`*.sock`), `/proc`, `/sys`, `/dev`, `/etc`, `/run`, `/var/run`, and the runtimes' storage folders. Paths with a comma or control characters are refused, because they could change the meaning of the `--mount` argument.
- **The conversation history is kept per work folder**, in `<data dir>/sessions/<folder name>-<id>/`, where the id comes from a hash of the folder's full path. The agent sees only the history of the folder it was started in.
- **A profile can name folders its tools write to** with `state: [.omc]`. Only while that profile is enabled, moatly mounts `/home/agent/<path>` writable from `<session>/profile-state/<path>`, so the content stays for the next run in the same work folder. Without such a profile, nothing else under `/home/agent` is writable. A state path may not be inside or contain another state path (of any enabled profile, or of the agent definition), and the agent's config folder is refused too.
- **moatly does not mount through symbolic links in its own folders.** Before mounting a history or state folder, moatly checks every part of the path below `<session>` with `lstat` and stops if one is a link or not a folder. The agent can write in those folders during a run; a link left there must not make the next run mount another folder of the host.
- **With Podman, every bind mount is relabeled for SELinux with the shared label (`relabel=shared`, the same as `:z`).** Without it, on an SELinux host the agent (`container_t`) cannot read a work folder labeled `user_home_t` or `user_tmp_t`. moatly does not turn SELinux off for the container (`label=disable`). The label is shared rather than private (`:Z`) because the same host path can be mounted by several containers at once: two moatly runs in the same work folder share the work folder and the session folders, and one relay serves several runs. A private label belongs to the container that mounted the path last, so the first container would lose access. moatly does not restore the old labels. Docker's `--mount` has no relabel option, so Docker mounts are unchanged.
- **With a local rootless Podman, the agent's container maps the host user to the agent's uid (`--userns=keep-id:uid=1000,gid=1000`).** Otherwise the agent's uid 1000 is a subordinate uid on the host, which cannot enter the session folders (mode 0700) or write to `/work` with `--rw`. moatly reads `podman info` (`Rootless` and `ServiceIsRemote`) on each run and adds the option only for `true false`. The rootful Podman machine on macOS and Docker are unchanged, and the relay and proxy containers never get it. The capabilities, `no-new-privileges` and SELinux stay as they are.
- **The agent's configuration file is written by moatly on every run and mounted read-only.** Its folder in the image is owned by root, so the agent cannot add its own configuration, such as extensions. The file is rewritten in place rather than replaced, because a replaced file can appear stale through some VM file sharing (seen with the Podman machine on macOS).

## Secrets

- **The agent's container never gets an API key**, as a variable or as a file.
- The LLM API key lives in `<data dir>/llm/key`. The folder `<data dir>/llm` (mode 0700) holds only that key. Only the back LLM relay mounts the folder, read-only, at `/run/secrets/llm`. moatly creates the folder if it is missing, and stops if it is a symbolic link, which would mount the link's target.
- A person saves it with `moatly login llm`, typing the key in a terminal with the input hidden. It refuses input that does not come from a terminal, so a key cannot be piped in by a script or an AI agent. It writes the file with mode 0600 in a folder with mode 0700 (through a temporary file in the same folder, then a rename), and stops without writing if the file or its folder is a symbolic link. `moatly logout llm` removes it. `moatly login` handles only the key: the LLM URL, model and `remote_approved` stay in the settings file.
- `moatly config` shows only whether the key is saved and its mode (from `lstat`); it never opens the file.
- The relay drops any `Authorization` header that the agent sends and adds `Bearer <key>` itself.
- The key file must be a regular file (not a symbolic link) with no group or other permissions. Otherwise moatly stops and tells the user to run `chmod 600`.
- The relay reads the key file on every request. `moatly login llm` replaces the file (rename). The relay mounts the folder, not the file, so it sees the new file without being recreated. On the Podman machine on macOS, the VM shows a file replaced by a rename as missing for a few seconds, so for that time the relay sends requests without a key; on Docker Desktop and on Linux it sees the new file at once. The key is not part of any name, hash or label.
- Some agents refuse to start without an API key variable. For those, the agent definition passes a dummy value; the real key is added by the relay.
- Secrets are put in place by a person (`moatly login`), not by an agent.
- **OpenTelemetry credentials** live in `<data dir>/otel/auth` (folder 0700, file 0600) as the whole `Authorization` value: `Basic <base64>` or `Bearer <token>`. Only the OpenTelemetry back relay mounts `<data dir>/otel/`, read-only, at `/run/secrets/otel`, and reads the file on every request; a value that is not one of those two forms is refused with a 500. A person saves it with `moatly login otel` (public key in the open, secret key hidden) or `moatly login otel --bearer` (token hidden), which refuse input that does not come from a terminal. `moatly logout otel` removes it.
- **MCP tokens** live per URL in `<data dir>/mcp/<hash>/token` (folders 0700, file 0600), where `<hash>` is the MCP relay's hash. Only that server's back relay mounts `<data dir>/mcp/<hash>/`, read-only, at `/run/secrets/mcp`, and reads the token on every request. Without the file it sends no token. A person saves a fixed token with `moatly mcp login <name> --token`, which works like `moatly login llm`; `moatly mcp remove <name>` removes it unless another name uses the same URL. A token belongs to its URL: if the URL in the settings changes, the token is not used. For a server that uses OAuth, moatly on the host writes the access token to the same file (see below).

## Configuration and profiles

Settings come from `~/.config/moatly/config.yaml` (or `$XDG_CONFIG_HOME/moatly/` if `XDG_CONFIG_HOME` is an absolute path). Data such as history and secrets go to `~/.local/share/moatly` (or `$XDG_DATA_HOME/moatly/`).

**Unknown fields are an error** in every settings file, profile and agent definition. A typo or a field from a newer version fails loudly, and a file cannot add an option that this version does not check.

### What can widen the sandbox, and what cannot

| Source | Can widen the sandbox? |
|---|---|
| `~/.config/moatly/config.yaml` (`profiles`, `workdir`, `llm.remote_approved`, `llm.ca_file`, `llm.insecure_skip_verify`, `mcp`, `otel`) | Yes. This is the user's own file. `moatly mcp add` writes `mcp` only from a terminal. |
| `-p <profile>`, `--rw` and `--out` on the command line | Yes. The user typed them. |
| Profiles in `~/.config/moatly/profiles/` | Only when enabled by one of the two above. |
| Environment variables that set a value | No. `MOATLY_LLM_URL`, `MOATLY_LLM_MODEL`, `MOATLY_LLM_CONTEXT`, `MOATLY_RUNTIME` and `MOATLY_AGENT` override one setting each, and none of them is a field that widens the sandbox. Those fields can be changed only in the settings file. |
| Environment variables that choose where files are | Yes, indirectly. `MOATLY_CONFIG`, `XDG_CONFIG_HOME` and `XDG_DATA_HOME` do not set anything themselves, but they choose which settings file is read (and with it the `profiles/` and `agents/` folders next to it) and which data folder holds the history, the leases and the API key. Whoever can set them can point moatly at a settings file that widens the sandbox. See below. |
| Files inside the work folder | No. moatly does not read settings from the work folder. Data the agent is asked to look at must not be able to change the sandbox. |
| Agent definitions | No. See [Agent definitions](#agent-definitions). |

`MOATLY_CONFIG` can point at another settings file, and `XDG_CONFIG_HOME` at another settings folder. Either still names a file in the user's own environment, so it is no stronger than editing `~/.config` directly: anyone who can set the environment of the user's shell can also edit that file. `MOATLY_CONFIG` must be an absolute path, so a relative path cannot pick up a settings file inside the work folder; a relative `XDG_CONFIG_HOME` or `XDG_DATA_HOME` is ignored, as the XDG rules say. The integration tests use `MOATLY_CONFIG` together with `XDG_DATA_HOME` to run without touching the user's real settings.

### Profiles

A profile adds egress destinations:

```yaml
egress:
  - docs.example.com:443
```

- Each entry must be `host:443` with a domain name. Wildcards, IP addresses, ranges and other ports are refused, so a profile cannot open a wide hole by accident.
- Entries are lower-cased before profiles are combined, so the same host is not listed twice.
- Profile names may contain only `a-z`, `0-9`, `-` and `_`, so a name cannot point outside the profiles folder.
- The proxy checks the entries a second time when it starts.

Profiles can also add tools to the agent's image:

```yaml
packages: [nmap]                      # distribution packages, installed with dnf
tools:                                # binaries pinned per architecture
  - name: omc                         # installed as /usr/local/bin/omc
    bin: omc                          # path inside the archive; omitted for a single binary
    amd64: { url: https://..., sha256: ... }
    arm64: { url: https://..., sha256: ... }
containerfile: extra/Containerfile    # escape hatch; relative to the profiles folder, or absolute
state: [.omc]                         # folders under /home/agent the tools write to
```

- **Downloads happen only at image build time, outside the sandbox.** The running agent stays on the internal network and still cannot fetch anything.
- **Every tool is pinned.** `url` must be `https://`, and `sha256` must be 64 hexadecimal digits (lower-cased on load). The build checks the download against it and stops on a mismatch. A tool needs at least one of `amd64` and `arm64`; if the architecture being built is missing, the build stops and names the tool and the architecture. URL templates are not used: each architecture's URL is written out, so what is downloaded is exactly what was reviewed.
- **The fields are checked on load.** Tool names match `^[a-z0-9][a-z0-9._-]*$`; `bin` is a relative path without `..`; package names match `^[A-Za-z0-9][A-Za-z0-9._+-]*$`, so options or spaces cannot be slipped into `dnf`. A URL ending in `.tar.gz`, `.tgz`, `.tar.bz2` or `.tar.xz` is an archive and needs `bin`; any other URL is a single binary and must not have one. Two enabled profiles with a tool of the same name but different downloads are refused rather than silently picking one.
- **`state` cannot widen the sandbox.** Each path is relative to `/home/agent`, checked like `bin` (no empty, absolute, `.` or `..` paths, no unusual characters). A path that is, contains, or is inside the folder of the agent's `config.path` is refused, because that folder is owned by root so that the agent cannot add its own configuration. A path that overlaps one of the agent definition's `state` folders is refused too, because two mounts of the same place would be ambiguous. moatly checks this when it knows both the profiles and the agent, before building anything, and names the path and the agent. The same path in several profiles is mounted once.
- **One extra image per set of enabled profiles.** moatly layers, in order, the packages of all profiles in one `dnf` step, then the tools, then each profile's `containerfile` in profile order, on top of `localhost/moatly-agent`. The result is tagged `localhost/moatly-agent:<hash>` and reused. The hash covers the base image's hash label, the normalized packages and tools, and the contents of each containerfile. With nothing to add, the base image is used as is.
- **A `containerfile` starts with `ARG BASE` and `FROM ${BASE}`.** moatly passes the image to build on with `--build-arg BASE=<image>`, and refuses a file that does not start this way. Its folder is the build context.
- **The agent never runs as root.** moatly always starts the agent with `--user 1000:1000` (the `agent` user of the base image), so a `USER root` in a containerfile affects only the build.

## Agent definitions

The agent is replaceable. Each agent is a YAML definition; goose is built in. A user definition with the same name as a built-in one replaces it.

A definition has only `name`, `command`, `config` (a path and a template), `env` and `state`. Decisions:

- **A definition cannot widen the sandbox.** It has no fields for networks, permissions or mounts, and unknown fields are refused at any depth. That is also why a user definition may safely replace a built-in one.
- **`config.path` and every `state` folder must be clean absolute paths under `/home/agent/`.**
- **`state` folders are the only writable places besides `/work` (with `--rw`), `/out` (with `--out`) and `/tmp`.** They are mounted from the per-folder session directory.
- **Templates get only the values the agent needs:** the mode (`ollama` or `openai`), the relay's URL, the model and the context length. They never get secrets.
- **An `env` variable whose template result is empty is not passed.** This lets a definition set a variable only in one mode.
- **Arguments after the agent name are appended to the definition's command.** `moatly goose --resume` runs `goose session --resume`. Flags for moatly go before the agent name.

## Runtimes

| Runtime | Status | Why |
|---|---|---|
| Podman | Supported | On macOS it runs in a Podman machine VM. Needs Podman 6.0 or later: Podman makes breaking changes only in a new major version, so the floor is the start of that major version. 5.x and older are not supported. |
| Docker | Supported (Docker Desktop on macOS) | Needs Docker Engine 28 or later for the `isolated` gateway mode (see below); an older engine would leave the host reachable from the sandbox. Docker on Linux is not supported; it would use the same arguments plus `host-gateway` for reaching a local LLM. |
| Apple container | Not supported | Choosing it is refused with a clear message. See below. |

**A runtime is supported only when the integration tests (`make integration`) pass on it.**

**The runtime's version is checked.** `moatly doctor` and the check before every start fail the `runtime` check, with `needs_human: true` and a hint to update, when the version is below the floor above. They read the server's (engine's) version, because the server builds the sandbox; on macOS that is the engine inside the VM, which can differ from the CLI. When the server cannot be reached (the Podman VM is stopped), they check the CLI's version instead. A version that cannot be read counts as too old.

`runtime: auto` (the default) tries Podman first, then Docker. It also looks in `/opt/podman/bin`, where the official Podman installer for macOS puts the binary, because that folder may not be on `PATH`. For Docker it also looks in `~/.docker/bin` and `/Applications/Docker.app/Contents/Resources/bin`, where Docker Desktop puts the CLI. `moatly doctor` uses the same search. When the runtime is found outside `PATH`, moatly adds its folder to the `PATH` of the runtime's process, so that helpers next to it (such as `docker-credential-desktop`, used when a build pulls a base image) are found.

**Differences between Podman and Docker that matter for the sandbox.**

- **The internal network's gateway.** Docker assigns the gateway address of an `--internal` bridge network to the bridge on the Docker host, so containers on it can reach host services that listen on that address or on `0.0.0.0` (on Docker Desktop, the VM; on Linux, the machine itself). moatly creates internal networks on Docker with `com.docker.network.bridge.gateway_mode_ipv4=isolated` (and `_ipv6`), available since Docker Engine 28, so the bridge has no address at all. An existing internal network without this mode is treated like a network that is not internal: moatly stops and tells you to remove it.
- **Proxy settings of the host.** The Docker CLI adds the proxies in `~/.docker/config.json` to every container, and Podman passes the host's proxy variables by default. moatly sets all ten proxy variables explicitly on every container (and passes `--http-proxy=false` to Podman), so neither reaches the sandbox. The integration tests (`tests/integration/testdata/workdir.txtar`) check this on Docker with a temporary `DOCKER_CONFIG` that has proxies.
- **Capabilities.** No container gets one back: moatly never passes `--cap-add`, so there is no difference to handle.
- **Network aliases.** The front LLM relay is attached to each further internal network with `network connect --alias moatly-llm`, which both runtimes accept in the same form.

**Why Apple container is not supported yet.** The sandbox can be built on it: the container starts as root, installs nftables rules that allow only the relays, then drops to UID 1000 with no capabilities and `no_new_privs` before starting the agent. It is still one step weaker than Podman or Docker:

| | Podman / Docker | Apple container |
|---|---|---|
| Where the network rules live | Outside the agent (in the runtime's network namespace). Becoming root inside does not remove them. | Inside the same guest kernel as the agent. If the agent regains root, it can remove them. |
| If the first layer breaks | The network rules still hold. | The network rules break with it. |
| Kernel attack surface | Reduced by the default seccomp filter. | No seccomp filter, and the agent can create user namespaces, which exposes more kernel code (such as nf_tables). |
| The host | Containers share the kernel of the host (or of the Podman machine VM). | Each container has its own VM, so the hypervisor is one more wall before the Mac. |

moatly will reconsider Apple container if it gains a way to keep the rules outside the agent, or to apply seccomp.

## Images and pinned binaries

moatly builds three images from definitions embedded in the binary: `localhost/moatly-agent`, `localhost/moatly-llm` and `localhost/moatly-proxy`.

- **Everything is installed at build time.** At run time the agent is on an internal network with a read-only image, so it cannot install anything.
- **Images are rebuilt only when their definition changes.** Each image carries a label with a hash of its definition. The relay containers carry a hash of their run arguments and are recreated only when it changes.
- **The agent image is based on Fedora** and contains the agent plus general tools: `python3`, `jq`, `ripgrep`, `git`, `less`, `findutils`, `tar`, `bzip2`, `gzip`, `file`, `procps` and `curl`. The base image is kept small so that moatly is useful with no profile at all.
- **Binaries downloaded at build time are pinned by version and SHA256.** If the content changes, the build stops. goose comes from a versioned release (not a moving tag such as `stable`).
- **Base images are pinned by digest.** Each `FROM` names a tag (for people to read) and the `sha256` digest of its multi-architecture manifest list (amd64 and arm64), so the same definition always builds from the same base. To update one, change both.
- **The agent image builds for amd64 and arm64.** The URL and SHA256 of each binary are fixed per architecture inside the build, and the build stops on any other architecture. The architecture comes from `TARGETARCH`, or from `uname -m` when the builder does not set it.
- **Images that are no longer used are removed.** Each set of profile tools gets its own image (`localhost/moatly-agent:<hash>`), so they pile up as profiles change. Each launch records when it used its profile image in `<data folder>/images.json`. When an agent exits, moatly removes, inside the same lock as the rest of the cleanup, the profile images not used for 14 days and the untagged moatly images (old layers left when an image is rebuilt). An image without a record, because `images.json` is missing or broken or the image is older than this feature, is counted from the day it is first seen, so nothing is removed at once. The 14 days are a constant, not a setting. Images in use by an moatly container are never removed. A failure prints one warning line and does not change the agent's exit code.
- **`moatly down --images` removes every moatly image that no running agent uses**, including `localhost/moatly-agent:latest`, `localhost/moatly-llm` and `localhost/moatly-proxy`. The next launch rebuilds them, which needs the internet. Images in use are listed as kept. `--dry-run` only lists.
- **An moatly image is recognized by both its name and its label.** It carries the `moatly.hash` label and its name starts with `localhost/moatly-`, or it has no name at all. An image someone builds from an moatly image inherits the label but has another name, so moatly leaves it alone. Other images, such as the Fedora base image, are never touched.
- **A profile image carries the names of the enabled profiles as a label** (`moatly.profiles`). `moatly down` shows them; nothing decides on them. Older images without the label are shown by name only.

Tools for a particular kind of work are not in the base image. For example, `yq` is in the example profile [`examples/profiles/docs.yaml`](../examples/profiles/docs.yaml), which users copy into their profiles folder. A tool that keeps its state in its own folder (such as `~/.omc` for omc) needs that folder in the profile's `state`, because the image is read-only. moatly itself does not mount anything for a particular tool.

## Known limits

These are limits of how the sandbox is built. For what moatly does not try to protect against at all, see [What moatly does not protect against](../README.md#what-moatly-does-not-protect-against) in the README.

| Limit | Details |
|---|---|
| Podman machine VM on macOS (rootful) | The gateway of each `moatly-internal-<hash>` is on the VM, so the agent can reach services that listen on `0.0.0.0` inside the VM. The network integration test (`tests/integration/net_test.go`) reports this as `KNOWN` and lists the open ports. |
| Data sent to an allowed destination | Not inspected. Once a destination is allowed by a profile, or a remote LLM by `remote_approved`, the agent can send it anything it can read. |
| What the LLM server does with a request | The relay refuses the request fields known to make a server fetch from outside (see [LLM relay](#llm-relay)). A server with its own fetching behind other fields, or behind the model itself, is not covered: choose an LLM server that does not reach out on its own. |
| Docker on Linux | Not supported. Only Docker Desktop on macOS is (see [Runtimes](#runtimes)). |
| Docker Engine older than 28 | It has no `isolated` gateway mode, which keeps the agent's internal network from reaching the Docker host (see [Runtimes](#runtimes)). Use Docker Engine 28 or later. |
| Left over after a crash | If moatly is killed (`kill -9`) or crashes, its proxy and network can stay. `moatly down` removes them once no agent uses them. |
| amd64 under emulation | An amd64 image run under emulation (`--platform linux/amd64` on an Apple silicon Mac) builds, but some tools, such as omc, crash in it. |
| Shared kernel | Containers share the host's kernel (or the Podman machine VM's kernel). A kernel vulnerability could break the isolation. |
