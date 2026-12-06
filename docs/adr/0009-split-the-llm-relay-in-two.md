# 0009. Split the LLM relay in two, joined by a unix socket

- Status: Accepted
- Date: 2026-12-06

## Context

With rootless Podman on Linux, a container on a normal bridge network cannot reach a service that listens only on the host's `127.0.0.1`, which is where a local LLM usually listens. Putting the relay on the host's network would reach it, but the relay is also attached to the agents' internal networks, and a container that joins both would bridge the sandbox to everything the host can reach.

## Decision

- The LLM relay of [0008](0008-go-llm-relay-one-per-upstream.md) is split into two containers:
  - the **front** is attached to the agents' internal networks and is what the agent talks to;
  - the **back** talks to the LLM and holds the API key (see [0014](0014-api-key-in-a-folder-mount.md)).
- The two are joined by a unix socket, not by a network, so no network connects the agents' side with the back's side.
- The back's network is chosen to be as narrow as possible: for an LLM on this machine with a local rootless Podman, a per-container `pasta` network with `--map-host-loopback`, so it can reach the host's loopback; otherwise `moatly-egress`. The host's network (`--network host`) is not used.
- macOS uses the same two-part design, so there is one implementation, not one per platform.

## Consequences

- A local LLM that listens only on `127.0.0.1` can be used with rootless Podman on Linux.
- The container that holds the key is not attached to any network the agent is on.
- Two containers per LLM instead of one.
- Docker on Linux and rootful Podman on Linux still cannot reach an LLM on `127.0.0.1` (Docker on Linux is not supported; see [0024](0024-linux-selinux-rootless-and-docker.md)).

## Alternatives considered

- **Run the relay with the host's network.** Reaches the LLM, but the same container would join the agents' networks and the host's network.
- **Ask users to make the LLM listen on all addresses.** Exposes the LLM to the local network.
- **A separate mechanism only for Linux.** Two implementations of the same thing to keep in sync.
