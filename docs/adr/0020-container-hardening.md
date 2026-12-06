# 0020. Container hardening

- Status: Accepted
- Date: 2026-12-05

## Context

The network keeps data in ([0004](0004-internal-network-with-no-route-out.md)). The host must also be protected from what the agent runs: privilege escalation, changes to the image, and resource exhaustion.

## Decision

Every container moatly starts, including the relays and proxies, gets the same arguments, and nothing can remove them:

- `--cap-drop ALL`: no capabilities. The runtime arguments accept only a short allow-list of capabilities for relay containers, one `--cap-add` each; no container currently gets one back.
- `--security-opt no-new-privileges`.
- `--read-only` with a `--tmpfs /tmp`: the image cannot be changed and nothing can be installed at run time.
- `--pids-limit 512`: a fork bomb cannot stop the host.
- The proxy environment variables set explicitly ([0004](0004-internal-network-with-no-route-out.md)).

The agent's container also gets:

- `--init`, because some tools (such as GNU `timeout`) do not work as PID 1 and child processes must be reaped;
- a non-root user (`agent`, UID 1000);
- a random name (`moatly-agent-<8 hex digits>`), so two runs in the same folder do not collide.

The LLM relay runs as root inside its container, so that it can read the key file, but with no capabilities, on a read-only image with no shell.

## Consequences

- A compromised agent has few ways to affect the host beyond a kernel vulnerability.
- Very parallel workloads may hit the process limit.
- Memory, CPU and `/tmp` size are not limited yet.
