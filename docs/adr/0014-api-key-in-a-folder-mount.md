# 0014. The API key lives in `<data>/llm/key`, read through a folder mount

- Status: Accepted
- Date: 2026-12-06
- Supersedes: [0013](0013-api-key-file-under-secrets.md)

## Context

Mounting the key as one file ([0013](0013-api-key-file-under-secrets.md)) meant the relay kept seeing the old key after `moatly login llm`, so moatly had to recreate the relay, cutting off running answers and keeping the key file's size and time in a label.

## Decision

- The key lives in `<data dir>/llm/key`. The `llm/` folder has mode 0700; there is no `secrets/` level.
- The relay part that talks to the LLM ([0009](0009-split-the-llm-relay-in-two.md)) mounts the `llm/` folder read-only and reads the key on every request, so a new key takes effect without recreating anything.
- The relay is no longer recreated when the key changes, and nothing about the key file goes into labels.
- There is no migration from the earlier location; moatly had not been released.

## Consequences

- `moatly login llm` takes effect on the next request, and running answers are not cut off.
- No trace of the key file is kept in container labels.
- The relay sees the whole `llm/` folder, so nothing else should be put there.
- On macOS with a Podman machine, a replaced key file can look missing inside the VM for a few seconds. During that time the relay sends requests without a key (an LLM that needs one answers 401); the key itself is never exposed.
- moatly creates the `llm/` folder (mode 0700) even when no key is saved, so a key saved while moatly runs is picked up. A `llm/` folder that is a symbolic link stops moatly and is reported by `moatly doctor`.
