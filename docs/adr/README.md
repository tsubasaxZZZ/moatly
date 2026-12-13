# Architecture Decision Records

This folder records the design decisions behind moatly: what was decided, why, and what was considered instead. [docs/design.md](../design.md) describes the current design; these records keep the history and the reasons. See [0001](0001-record-architecture-decisions.md) for how they are used.

## Index

| No. | Title | Status |
|---|---|---|
| 0001 | [Record architecture decisions](0001-record-architecture-decisions.md) | Accepted |
| 0002 | [Build our own sandbox on existing container runtimes](0002-own-sandbox-on-container-runtimes.md) | Accepted |
| 0003 | [Supported runtimes and version floors](0003-supported-runtimes-and-version-floors.md) | Accepted |
| 0004 | [The agent runs on an internal network with no route out](0004-internal-network-with-no-route-out.md) | Accepted |
| 0005 | [Egress goes through an allow-list proxy](0005-egress-through-an-allow-list-proxy.md) | Accepted |
| 0006 | [One internal network and proxy per destination set](0006-one-network-and-proxy-per-destination-set.md) | Accepted |
| 0007 | [The LLM relay is an nginx allow-list](0007-llm-relay-as-an-nginx-allow-list.md) | Superseded by [0008](0008-go-llm-relay-one-per-upstream.md) |
| 0008 | [A Go LLM relay that fixes the model and refuses fetching inputs, one per upstream](0008-go-llm-relay-one-per-upstream.md) | Accepted |
| 0009 | [Split the LLM relay in two, joined by a unix socket](0009-split-the-llm-relay-in-two.md) | Accepted |
| 0010 | [An LLM outside the machine needs approval in the settings file](0010-remote-llm-needs-approval-in-settings.md) | Accepted |
| 0011 | [Check the host before starting: doctor and preflight](0011-check-the-host-before-starting.md) | Accepted |
| 0012 | [Secrets stay out of the agent's container; a person puts them in place](0012-secrets-stay-out-of-the-agent.md) | Accepted |
| 0013 | [The API key is one file under `secrets/`, and the relay is recreated when it changes](0013-api-key-file-under-secrets.md) | Superseded by [0014](0014-api-key-in-a-folder-mount.md) |
| 0014 | [The API key lives in `<data>/llm/key`, read through a folder mount](0014-api-key-in-a-folder-mount.md) | Accepted |
| 0015 | [The work folder: read-only by default, never the home folder](0015-the-work-folder-mount.md) | Accepted |
| 0016 | [Writable places: conversation history and state folders](0016-writable-places-history-and-state.md) | Accepted |
| 0017 | [Only the user widens the sandbox](0017-only-the-user-widens-the-sandbox.md) | Accepted |
| 0018 | [Profiles add tools at build time](0018-profiles-add-tools-at-build-time.md) | Accepted |
| 0019 | [Agents are replaceable YAML definitions that cannot widen the sandbox](0019-replaceable-agent-definitions.md) | Accepted |
| 0020 | [Container hardening](0020-container-hardening.md) | Accepted |
| 0021 | [Images are built from pinned sources](0021-pinned-images.md) | Accepted |
| 0022 | [Unused images are cleaned up](0022-image-cleanup.md) | Accepted |
| 0023 | [Leases, cleanup and orphaned agents](0023-leases-cleanup-and-orphaned-agents.md) | Accepted |
| 0024 | [Linux: SELinux relabeling, rootless user mapping, and no Docker on Linux](0024-linux-selinux-rootless-and-docker.md) | Accepted |
| 0025 | [Distribution: release binaries, an install script, Homebrew, and a setup guide for AI agents](0025-distribution.md) | Accepted |
| 0026 | [Command-line shape](0026-command-line-shape.md) | Accepted |
| 0027 | [State the promise as a mechanism, and list what is not protected](0027-promise-as-a-mechanism.md) | Accepted |
| 0028 | [Integration tests in Go and testscript](0028-integration-tests-in-go-and-testscript.md) | Accepted |
| 0029 | [Remote MCP servers go through the split relay; tokens stay on the relay](0029-remote-mcp-through-the-relay.md) | Accepted |
| 0030 | [MCP servers that use OAuth: a person signs in on the host, and moatly on the host renews the token](0030-mcp-oauth-sign-in-on-the-host.md) | Accepted |
| 0031 | [With `--rw`, `.git` stays read-only; other files that run later are documented](0031-git-read-only-with-rw.md) | Accepted |
| 0032 | [TLS for an LLM with a private CA or a self-signed certificate](0032-llm-tls-private-ca-or-self-signed.md) | Accepted |
| 0033 | [`--out`: a writable folder for results, with the work folder kept read-only](0033-out-folder-for-results.md) | Accepted |
| 0034 | [The agent's OpenTelemetry goes through the split relay; credentials stay on the relay](0034-otel-through-the-relay.md) | Accepted (changed in part by 0035) |
| 0035 | [One back relay for MCP and OpenTelemetry, with its rules in a table in the code](0035-one-service-relay-with-rules-in-code.md) | Accepted |

## Adding an ADR

Add an ADR when you change the sandbox, how secrets are handled, the command line, or another decision recorded here.

1. Copy the template below into `NNNN-<kebab-title>.md`, with the next free number.
2. Fill it in. Keep it to one decision, or to one group of closely related decisions listed in Decision.
3. If it replaces an earlier ADR, change that ADR's status to `Superseded by [NNNN](NNNN-<kebab-title>.md)` and leave the rest of it as it was. Add `Supersedes:` to the new one.
4. Add it to the index above, and update [docs/design.md](../design.md) if the current design changes.

```markdown
# NNNN. Title

- Status: Accepted
- Date: YYYY-MM-DD

## Context

What problem or force makes a decision necessary.

## Decision

What was decided. Small related decisions go here as a list.

## Consequences

What becomes better, and what it costs.

## Alternatives considered

(Optional) What else was considered, and why it was not chosen.
```
