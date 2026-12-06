# 0026. Command-line shape

- Status: Accepted
- Date: 2026-12-05

## Context

moatly should be as easy to start as the agent itself: type one word in the folder you want the agent to work on. Everything that widens the sandbox must still be visible in what the user types or in their own settings.

## Decision

- `moatly` in any folder starts the default agent with that folder at `/work`. `moatly <agent> [agent args...]` starts another agent; arguments after the agent name go to the agent.
- Flags before the agent name: `--rw` (writable work folder), `-p <profile>` (enable a profile), `--shell` (a shell in the sandbox instead of the agent; it may be followed by an agent name to use that agent's settings and history).
- Subcommands: `doctor [--json]` ([0011](0011-check-the-host-before-starting.md)), `down [--images] [--dry-run]` ([0023](0023-leases-cleanup-and-orphaned-agents.md)), `login llm` and `logout llm` ([0012](0012-secrets-stay-out-of-the-agent.md)), and `config [--json]`, which shows the settings in effect, where each comes from, the file locations and whether a key is saved, and changes nothing. Their names are reserved as agent names.
- There is no `setup` command, and no option to override the home-folder check ([0015](0015-the-work-folder-mount.md)).
- Messages, `--help` and the documentation are in English. The README also has a Japanese version.

## Consequences

- The common case is one word.
- Subcommand names cannot be used as agent names.
- Settings that only a person should change (LLM URL, model, `remote_approved`, profiles) are edited in the settings file, not through the command line.
