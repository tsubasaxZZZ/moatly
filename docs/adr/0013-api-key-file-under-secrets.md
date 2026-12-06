# 0013. The API key is one file under `secrets/`, and the relay is recreated when it changes

- Status: Superseded by [0014](0014-api-key-in-a-folder-mount.md)
- Date: 2026-12-05

## Context

The relay needs the key ([0012](0012-secrets-stay-out-of-the-agent.md)). It must not appear in names, labels or hashes that anyone can list.

## Decision

- The key lives in `<data dir>/secrets/llm-key`, mode 0600, in a folder with mode 0700.
- The relay mounts this one file read-only and reads it on every request.
- `moatly login llm` replaces the file with a rename, and a mount of one file keeps showing the old file. So moatly recreates the relay when the key changes. To detect a change it puts the file's size and modification time, not its content, into the relay's hash label. The key is not part of any container, network or proxy name.

## Consequences

- A new key took effect at the next launch, at the cost of recreating the relay; an answer that another agent was receiving at that moment was cut off.
- Size and modification time in a label are a small trace of the key file's history.
