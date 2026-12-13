# 0035. One back relay for MCP and OpenTelemetry, with its rules in a table in the code

- Status: Accepted
- Date: 2026-12-13

## Context

The back relay for a remote MCP server ([0029](0029-remote-mcp-through-the-relay.md), `LLM_ROLE=mcp`) and the one for OpenTelemetry ([0034](0034-otel-through-the-relay.md), `LLM_ROLE=otel`) were written as two kinds of relay. They do almost the same work: let through only some methods and one path, cap the body, drop the agent's headers, read a secret file on every request and put it in `Authorization`, drop `Set-Cookie` and `WWW-Authenticate`, and log only the method, the path and the status. The code was repeated, and so were the names (`moatly-mcp-*`, `moatly-otel-*`), the clean-up, the hash of the destination set and the checks of the secret files.

`otel:` also had `headers` (sent upstream) and `signals` (`traces`, `metrics`, `logs`). `headers` let the settings file add headers to every request and needed its own checks (no secrets, no headers the relay sets, no control characters). Only traces are used.

## Decision

- **One back relay role, `LLM_ROLE=service`.** The kind is passed in `SVC_KIND` (`mcp` or `otel`). The front relay is still the LLM front relay (`LLM_ROLE=front`).
- **The rules are a table in the relay's code** (`policies` in `containers/llm/service.go`), one entry per kind: the methods, the path the agent may use and the path upstream, the headers passed on, the body limit, whether answers are streamed, where the secret file is, how it becomes `Authorization` (MCP: `Bearer <token>`; OpenTelemetry: the line as saved, `Basic …` or `Bearer …`), and what happens on a `401` (MCP: `502` with the `moatly mcp login` hint; OpenTelemetry: passed on).
  - moatly passes only the kind, the destination (`SVC_UPSTREAM`, `SVC_HOST_HEADER`), the path of the URL in the settings (`SVC_PATH`) and, for MCP, the name (`SVC_NAME`). A kind that is not in the table does not start.
  - The rules are not in environment variables or in a file the relay reads. The relay image is built from the code embedded in moatly, so the rules are fixed by the version of moatly. Whatever starts the relay, and whatever is written in the settings or in a profile, cannot widen what the relay lets through. A different rule is a code change that is reviewed and tested.
- **Names.** Front `moatly-svc-<hash>`, back `moatly-svcup-<hash>`, socket volume `moatly-svcsock-<hash>`. `<hash>` is the first 12 hex digits of the SHA-256 of the kind and the URL as written, one per line, so MCP and OpenTelemetry on the same URL do not collide. The destination-set hash ([0006](0006-one-network-and-proxy-per-destination-set.md)) gets one line `svc=<hash>` per relay, sorted, instead of `mcp=` and `otel=` lines. Internal networks of starts with MCP or OpenTelemetry get new names once.
- **Clean-up still finds the old names.** `moatly down` and the clean-up after a run also find and remove `moatly-mcp-*`, `moatly-mcpup-*`, `moatly-mcpsock-*`, `moatly-otel-*`, `moatly-otelup-*` and `moatly-otelsock-*` left by v0.4.0 and earlier.
- **`otel:` is `endpoint` and `capture_content` only; only traces are sent.** `headers` and `signals` are removed. A settings file that still has them is refused as an unknown field. The agent gets `OTEL_TRACES_EXPORTER=otlp` and `OTEL_METRICS_EXPORTER=none`, `OTEL_LOGS_EXPORTER=none`. The relay lets through only `POST /v1/traces`.
- **What stays the same.** What the agent sees, what reaches the server, the log lines, the status codes (403, 413, 500, 502), the commands (`moatly mcp login`, `moatly login otel [--bearer]`, `moatly logout otel`), where the secrets are saved and where they are mounted (`/run/secrets/mcp`, `/run/secrets/otel`).

## Consequences

- One implementation of the back part for both kinds. A new kind is a new entry in the table, with its tests.
- A user cannot add headers to OpenTelemetry requests, and cannot send metrics or logs. An endpoint that needs another header is not supported until moatly adds it to the table.
- After upgrading, a settings file with `otel.headers` or `otel.signals` stops moatly until those lines are removed.

## Alternatives considered

- **Keep two kinds of relay.** The repeated code would keep growing with each new kind.
- **Pass the rules in environment variables, or read them from a file.** Whatever starts the relay could then widen what it lets through, and a mistake in moatly or in a settings file could open a path or a method. The table in the code cannot be changed at run time.
- **Let the settings file or a profile choose the rules.** That is a separate feature; it would need its own design for approval, like the other fields that widen the sandbox ([0017](0017-only-the-user-widens-the-sandbox.md)).
