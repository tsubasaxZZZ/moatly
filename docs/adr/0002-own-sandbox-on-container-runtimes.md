# 0002. Build our own sandbox on existing container runtimes

- Status: Accepted
- Date: 2026-12-06

## Context

moatly lets an untrusted AI agent work on data that must stay on the user's machine. The agent may be steered by instructions hidden in that data (prompt injection), so the protection must come from what the agent cannot do, not from how it behaves.

The isolation can come from:

1. moatly's own isolation layer (its own VM or OS sandbox),
2. existing sandbox tools that run a shared gateway service, with moatly as a thin layer on top,
3. container runtimes the user already trusts (Podman, Docker), with moatly building the networks, permissions and mounts itself.

An experiment showed that a gateway-based tool could meet the same checks as moatly on both Linux and macOS. It would have reduced the code moatly maintains. But such a tool runs one gateway per machine, and with more than one gateway on the same runtime the gateways can stop each other's sandboxes. Users who already run that tool for other work would be affected by installing moatly.

## Decision

- moatly builds its own sandbox on top of a container runtime (option 3).
- moatly does not build its own VM or OS-level isolation (option 1).
- moatly does not depend on a shared gateway service (option 2), because it must not affect other software on the user's machine.
- The sandbox (networks, permissions, mounts) is decided by moatly itself; nothing it reads can widen it (see [0017](0017-only-the-user-widens-the-sandbox.md)).

## Consequences

- Users need only a container runtime they likely already have.
- moatly does not interfere with other sandboxes or gateways on the same machine.
- moatly maintains the sandbox logic itself, and its strength is bounded by the runtime and the kernel (a shared kernel; see [0003](0003-supported-runtimes-and-version-floors.md)).
- The gateway-based option may be reconsidered if several independent installations can run side by side on one machine.

## Alternatives considered

- **Own VM or OS sandbox.** More work and more to get wrong than reusing runtimes that are already trusted.
- **A thin layer on a gateway-based sandbox tool.** Less code to maintain, but it adds a resident service and can disturb the user's existing use of that tool.
