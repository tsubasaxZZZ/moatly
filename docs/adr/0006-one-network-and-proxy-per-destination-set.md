# 0006. One internal network and proxy per destination set

- Status: Accepted
- Date: 2026-12-06

## Context

At first, every launch shared one internal network and one proxy. When a second launch started with other profiles, it rewrote the shared proxy's allow-list, which widened the sandbox of an agent that was already running.

## Decision

- Each set of destinations gets its own internal network `moatly-internal-<hash>` and its own proxy `moatly-proxy-<hash>`. The set is the enabled profiles' `egress` entries, lower-cased, sorted and de-duplicated, followed by the line `relay=<llm>` that names the LLM relay; `<hash>` is the first 12 hex digits of the SHA-256 of these lines.
- Two launches with the same destinations and LLM share a network and a proxy, even if their profiles have different names. No profile is a set of its own.
- On its own network the proxy answers to the alias `moatly-proxy`, so the agent's proxy settings are the same for every set.
- Starting a launch never changes a running proxy.
- Networks and proxies that are no longer used are removed (see [0023](0023-leases-cleanup-and-orphaned-agents.md)).

## Consequences

- One launch cannot widen another launch's sandbox, and agents with different destinations cannot reach each other or each other's proxy.
- More networks and containers exist at once, and they need cleaning up.
- Because the relay is part of the set, exactly one relay is attached to each internal network.

## Alternatives considered

- **One shared proxy whose allow-list is the union of all running launches.** Simpler, but it widens every agent's sandbox to the widest one.
