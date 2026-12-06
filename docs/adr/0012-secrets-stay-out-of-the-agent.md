# 0012. Secrets stay out of the agent's container; a person puts them in place

- Status: Accepted
- Date: 2026-12-05

## Context

Anything the agent can read can leave through the LLM or an allowed destination. An API key in the agent's container would be one prompt injection away from leaking. Agents that help set moatly up are untrusted in the same way, so they must not handle keys either.

## Decision

- The agent's container never gets an API key, as a variable or as a file. Only the relay that needs a key holds it, drops any `Authorization` header the agent sends, and adds its own.
- Some agents refuse to start without an API key variable; their definition passes a dummy value.
- **A person saves the key with `moatly login llm`**: it reads from a terminal only, with input hidden, and refuses input that does not come from a terminal, so a script or an AI agent cannot pipe a key in. It asks before overwriting an existing key. It writes through a temporary file (mode 0600) in the same folder and a rename, and stops if the file or its folder is a symbolic link.
- `moatly logout llm` removes the key.
- `moatly login` handles only the key. The LLM URL, model and `remote_approved` stay in the settings file, written by a person.
- `moatly config` shows only whether the key exists and its mode, from `lstat`; it never opens the file.
- The key file must be a regular file with no group or other permissions; otherwise moatly stops.
- Where the key lives: see [0013](0013-api-key-file-under-secrets.md) (superseded) and [0014](0014-api-key-in-a-folder-mount.md).

## Consequences

- A prompt injection in the agent cannot read the key.
- Setting moatly up with an AI agent always needs a person for the key.
- A person can still give the key to a remote LLM they do not trust; that is their choice, recorded by `remote_approved` ([0010](0010-remote-llm-needs-approval-in-settings.md)).
