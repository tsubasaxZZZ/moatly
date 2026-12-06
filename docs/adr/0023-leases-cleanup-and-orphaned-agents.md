# 0023. Leases, cleanup and orphaned agents

- Status: Accepted
- Date: 2026-12-06

## Context

Per-set networks, proxies and relays ([0006](0006-one-network-and-proxy-per-destination-set.md), [0008](0008-go-llm-relay-one-per-upstream.md)) pile up unless removed, but removing one that another launch is using or just creating would break that launch. A launch that is killed can also leave its agent running with nobody attached.

## Decision

- **moatly runs the runtime as a child process** rather than replacing itself with it, so it can clean up after the agent exits. It passes Ctrl-C, SIGTERM and SIGHUP on and exits with the agent's exit code.
- **When an agent exits**, moatly removes its set's proxy and network if no other running agent uses them, each LLM relay none of whose networks is in use, and `moatly-egress` when nothing uses it. A failure prints one warning and does not change the exit code.
- **`moatly down`** does the same for every set, and removes what a crashed launch left behind; `--dry-run` only lists. History, settings and images (unless `--images`) are never removed.
- **Creating and removing are serialized by a lock file** in the data folder. Each launch holds a **lease** file (with `flock`) from before its networks are created until its agent exits. A cleanup checks again, inside the lock, that a set is unused. "In use" is decided by the agent containers attached to a network and by live leases.
- **Orphaned agents are stopped.** Each agent container carries the name of its lease and an ID of its data folder (the first 12 hex digits of the SHA-256 of the folder's absolute path). An agent from the same data folder whose lease has no live holder is orphaned and is stopped, then its set is cleaned up. This happens when an agent exits, in `moatly down`, and when a launch starts. Agents from another data folder, and agents without these labels, are never assumed to be orphaned.

## Consequences

- Users rarely need `moatly down`; it is there for crashes.
- Several moatly installations (different data folders, such as the one the integration tests use) do not stop each other's agents.
- Starting takes longer, because it checks for leftovers under a lock.
