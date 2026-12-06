# 0016. Writable places: conversation history and state folders

- Status: Accepted
- Date: 2026-12-05

## Context

The image is read-only ([0020](0020-container-hardening.md)), but agents and their tools need to keep some files between runs: the conversation history, the agent's own state, and state of tools added by profiles. Each writable place is also a place where a compromised agent can leave something for the next run.

## Decision

- **The conversation history is kept per work folder**, in `<data dir>/sessions/<folder name>-<id>/`, where the id comes from a hash of the folder's full path. The agent sees only the history of the folder it was started in.
- The only writable places in the agent's container are `/work` (with `--rw`), `/tmp`, the agent definition's `state` folders and the enabled profiles' `state` folders. All are mounted from the session folder.
- **A profile names the folders its tools write to** with `state: [<path>]`, relative to `/home/agent`. They are mounted from `<session>/profile-state/<path>` (mode 0700), only while that profile is enabled. Earlier, moatly mounted one tool's folder itself; that was moved into the example profile.
- A state path may not be inside or contain another state path (of any enabled profile or of the agent definition). An overlap with the folder of the agent's configuration file is refused, so the agent cannot add its own configuration.
- **moatly does not mount through symbolic links in its own folders.** Before mounting a history or state folder, every part of the path below the session folder is checked with `lstat`; a link or non-folder stops moatly. A link left there by the agent must not make the next run mount another folder of the host.
- **The agent's configuration file is written by moatly on every run and mounted read-only**, in a folder owned by root. It is rewritten in place rather than replaced, because a replaced file can appear stale through some VM file sharing.

## Consequences

- Agents and tools that need to remember things work, within the session folder of one work folder.
- The history keeps copies of what the agent read. moatly does not remove it, not even with `moatly down`; this is documented.
- Nested state paths are refused even where they would be harmless, to keep the link checks simple.
