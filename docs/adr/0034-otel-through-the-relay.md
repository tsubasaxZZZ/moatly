# 0034. The agent's OpenTelemetry goes through the split relay; credentials stay on the relay

- Status: Accepted (changed in part by [0035](0035-one-service-relay-with-rules-in-code.md): one back relay for MCP and OpenTelemetry, and `otel:` without `headers` and `signals`)
- Date: 2026-12-13

## Context

People want to see what the agent did: each LLM call with its tokens and time, and each tool call. goose can export OpenTelemetry over OTLP/HTTP when `OTEL_EXPORTER_OTLP_ENDPOINT` and related variables are set, and a self-hosted Langfuse or an OpenTelemetry collector on the same machine can show it.

The agent's container has no route out ([0004](0004-internal-network-with-no-route-out.md)), and profiles can only open `host:443` by name ([0005](0005-egress-through-an-allow-list-proxy.md)), so `http://localhost:3000` cannot be reached from inside. A trace is also a way out for data: goose's spans can carry the prompt, the answers and the tool arguments, even with message capture turned off (goose's documentation says so for some older fields). Langfuse needs credentials (a public key and a secret key, sent as Basic authentication), and secrets never enter the agent's container ([0012](0012-secrets-stay-out-of-the-agent.md)).

The LLM and remote MCP servers already go through a relay split in two ([0009](0009-split-the-llm-relay-in-two.md), [0029](0029-remote-mcp-through-the-relay.md)).

## Decision

- **Settings in the settings file only.** `otel:` in `~/.config/moatly/config.yaml` with `endpoint` (the OTLP/HTTP base; goose adds `/v1/traces` and so on), optional `headers` (not secret), optional `signals` (`traces`, `metrics`, `logs`; only `traces` by default) and optional `capture_content` (false by default). ([0035](0035-one-service-relay-with-rules-in-code.md) removed `headers` and `signals`: only traces are sent.) Profiles, flags and environment variables cannot set it. Writing it in the settings file is the approval to send traces there, as `llm.ca_file` is in [0032](0032-llm-tls-private-ca-or-self-signed.md). Without `endpoint`, nothing starts and nothing is passed to the agent.
- **The same URL rules as an MCP server.** `http` or `https`; outside this machine only `https`. No user name, query or `#`. A trailing `/` is removed. `headers` refuses headers that carry a secret (`Authorization`, `Proxy-Authorization`, `Cookie`, `X-Api-Key`, `Api-Key`) and headers the relay sets (`Host`, `Content-Type`, `Content-Length`, `Content-Encoding` and the hop-by-hop headers), and values with control characters.
- **Credentials are typed by a person.** `moatly login otel` asks for the public key (user name) in the open and the secret key (password) hidden, and saves `Basic base64(<public>:<secret>)`. `moatly login otel --bearer` asks for a token, hidden, and saves `Bearer <token>`. Both refuse input that does not come from a terminal. The value is saved in `<data>/otel/auth` (folder 0700, file 0600); `moatly logout otel` removes it. A collector that needs no credentials (a local Jaeger or OpenTelemetry collector) works without `moatly login otel`.
- **One relay, the same split as the LLM and MCP.** The relay image is the same (`containers/llm`); `LLM_ROLE=otel` selects the OpenTelemetry back part. (Since [0035](0035-one-service-relay-with-rules-in-code.md), it is `LLM_ROLE=service` with `SVC_KIND=otel`, the relays are `moatly-svc-<hash>`, `moatly-svcup-<hash>` and `moatly-svcsock-<hash>`, and `<hash>` is taken from the kind and the endpoint.) The front part is `moatly-otel-<hash>` on the agent's internal network, the back part is `moatly-otelup-<hash>`, joined by the volume `moatly-otelsock-<hash>`. `<hash>` is taken from the endpoint, the signals and the headers, so changing the settings gives a new relay. The back part reaches a local endpoint the same way the LLM and MCP back parts do (on Linux with rootless Podman, its own `pasta` with `--map-host-loopback`). Only `<data>/otel/` is mounted, read-only, into the back part, which reads the file on every request.
- **What the back part lets through.** Only `POST` on `/v1/<signal>` for the signals in the settings. It sends them to `<endpoint path>/v1/<signal>` on the configured host. It forwards only `Content-Type`, `Content-Encoding` and `Accept`, drops the agent's `Authorization` and every other header, adds the configured `headers` and the saved `Authorization`. Bodies over 16 MiB are refused. `Set-Cookie` and `WWW-Authenticate` are not passed back.
- **What the agent gets.** `OTEL_EXPORTER_OTLP_ENDPOINT=http://moatly-otel-<hash>:11434`, `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`, `OTEL_{TRACES,METRICS,LOGS}_EXPORTER` set to `otlp` for the signals in the settings and `none` for the others, and `OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT=true` only with `capture_content: true`. The front relay's name is added to `NO_PROXY`. moatly's values win over an agent definition's `env`. No credentials.
- **No `TRACEPARENT`.** goose reads a parent span only from the `_meta.traceparent` of an ACP request, not from the environment, so moatly does not pass the host's `TRACEPARENT`.
- **The internal network depends on the relay.** The relay's hash joins the destination-set hash as a line `otel=<hash>` (since [0035](0035-one-service-relay-with-rules-in-code.md), a line `svc=<hash>`) ([0006](0006-one-network-and-proxy-per-destination-set.md)). Without `otel:` the hash is the same as before.
- **Showing what is in use.** `moatly config` shows the endpoint, the signals, the names of the headers, `capture_content` and whether credentials are saved. `moatly doctor` gains a tenth check, `otel`, which fails when the credentials file is not a private regular file. None of them read the credentials.
- **Langfuse itself is not part of moatly.** The documentation points to Langfuse's own self-hosting guide.

## Consequences

- People can see the agent's LLM calls and tool calls in their own Langfuse or collector, and the credentials never reach the agent.
- Traces are data that leaves the sandbox. With `capture_content: false`, goose still puts some content into older fields; an endpoint outside this machine should be one the user trusts with the data the agent reads.
- The relay adds two containers and a volume while an agent with `otel:` runs. They are removed with the rest when the agent exits, or by `moatly down`.
- Only OTLP over HTTP. gRPC is not supported (goose's build and Langfuse do not use it).
- The agent's spans do not join a trace started on the host.

## Alternatives considered

- **Add the endpoint's host to a profile's `egress`.** Only `host:443` can be opened, a local endpoint cannot be reached, and the credentials would have to be in the agent's environment.
- **Pass the credentials to goose in `OTEL_EXPORTER_OTLP_HEADERS`.** The agent could read them and send them anywhere it can reach.
- **Allow `otel:` in profiles or environment variables.** Sending traces is a way out for data; like the other fields that widen the sandbox, it is set only in the user's own settings file.
- **A separate relay image.** It would repeat the front part, the socket handling and the hardening of the LLM relay.
