# 0003. Supported runtimes and version floors

- Status: Accepted
- Date: 2026-12-06

## Context

The sandbox is built from the runtime's networks, capabilities and mounts. A runtime that builds them differently, or an older version that lacks a feature, can silently weaken the sandbox. Supporting a runtime must therefore mean that the sandbox has been checked on it.

## Decision

- **A runtime is supported only when the integration tests (`make integration`) pass on it.**
- Supported: **Podman** (6.0 or later) and **Docker** (Docker Engine 28 or later; Docker Desktop on macOS). Docker on Linux is not supported (see [0024](0024-linux-selinux-rootless-and-docker.md)).
- **Apple container is not supported.** Choosing it is refused with a clear message. The sandbox can be built on it, but its network rules live inside the same guest kernel as the agent, and there is no seccomp filter: an agent that regains root can remove the rules, and the kernel attack surface is larger. It may be reconsidered if it gains a way to keep the rules outside the agent or to apply seccomp.
- **Version floors.** Podman 6.0, because Podman makes breaking changes only in a new major version. Docker Engine 28, because it is the first with the `isolated` gateway mode for internal networks (see [0004](0004-internal-network-with-no-route-out.md)). The server's (engine's) version is checked, because the server builds the sandbox; if it cannot be reached, the CLI's version is used. A version that cannot be read counts as too old. `moatly doctor` and the check before every start fail on an older version.
- `runtime: auto` tries Podman first, then Docker. It also looks in the folders where the official installers put the binaries when they are not on `PATH`, and adds the runtime's folder to the `PATH` of the runtime's process so that helpers next to it are found.

## Consequences

- What "supported" means is concrete and testable.
- Users of older runtimes are stopped with a clear reason instead of getting a weaker sandbox.
- macOS users who prefer Apple's runtime cannot use it yet.
- Containers share a kernel (the host's or the VM's), so a kernel vulnerability can break the isolation. This is a known limit.
