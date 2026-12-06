# 0004. The agent runs on an internal network with no route out

- Status: Accepted
- Date: 2026-12-05

## Context

The agent is untrusted. If it can open any network connection, it can send the data it reads anywhere. Filtering what it sends is not reliable; removing the route is.

## Decision

- The agent's container is attached only to an internal network (created with `--internal`): no route to the outside and no external DNS, so the agent can neither connect by IP address nor leak data through name lookups.
- The only things the agent can reach on that network are the LLM relay and, when a profile is enabled, the allow-list proxy (see [0005](0005-egress-through-an-allow-list-proxy.md), [0008](0008-go-llm-relay-one-per-upstream.md)). Only those relay containers are also attached to a normal network, `moatly-egress`.
- moatly attaches containers only to networks whose names start with `moatly-`. The runtime's special names (`host`, `bridge`, `container:…`) cannot be passed, and running without a network (which would mean the runtime's default network) is refused.
- If a network with moatly's internal name exists but is not internal, moatly stops and tells the user how to remove it, because it would break the sandbox without any visible sign.
- On Docker, internal networks are created with the gateway mode `isolated` (IPv4 and IPv6), so the bridge has no address the agent could use to reach host services. An existing internal network without this mode is treated as not internal.
- The ten proxy environment variables (`HTTP_PROXY`, `https_proxy` and so on) are always set explicitly on every container, empty unless moatly sets them, and Podman also gets `--http-proxy=false`. Runtimes copy proxy settings from the host, and a proxy URL can contain credentials.
- A local LLM is reached through the host name the runtime provides, and only the relays use it. The agent cannot reach the host directly.

## Consequences

- The default is "reaches nothing but the LLM". Any further way out is an explicit, allow-listed addition.
- On a rootful Podman machine on macOS, the internal network's gateway is on the VM, so the agent can reach services listening on `0.0.0.0` inside the VM. This is a known limit, reported by the integration tests.
- Tools that need the internet at run time do not work in the agent; they must be added at build time (see [0018](0018-profiles-add-tools-at-build-time.md)).
