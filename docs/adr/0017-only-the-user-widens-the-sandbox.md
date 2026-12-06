# 0017. Only the user widens the sandbox

- Status: Accepted
- Date: 2026-12-05

## Context

moatly reads settings, profiles and agent definitions. If any of them could be supplied by the data the agent works on, or by something the agent controls, the data could widen its own sandbox.

## Decision

- **moatly decides the sandbox.** Networks, permissions and mounts are built by moatly. Agent definitions and profiles cannot widen them by themselves.
- **Only two things widen the sandbox**: the user's settings file (`~/.config/moatly/config.yaml`, or under an absolute `XDG_CONFIG_HOME`), with `profiles`, `workdir` and `llm.remote_approved`; and the command line (`-p <profile>`, `--rw`). Profiles in the profiles folder take effect only when one of these enables them.
- **The default reaches nothing**: with no profile, only the LLM relay.
- **moatly does not read settings from the work folder.**
- **Environment variables cannot widen the sandbox.** Only `MOATLY_LLM_URL`, `MOATLY_LLM_MODEL`, `MOATLY_LLM_CONTEXT`, `MOATLY_RUNTIME` and `MOATLY_AGENT` set values, and none of them is a field that widens it.
- `MOATLY_CONFIG` (another settings file) is kept, and must be an absolute path. Like `XDG_CONFIG_HOME` and `XDG_DATA_HOME`, it chooses which of the user's own files are read. Whoever can set these can also edit `~/.config` directly, so they are no stronger. A relative `XDG_*` path is ignored, as the XDG rules say.
- **Unknown fields are an error** in every settings file, profile and agent definition, at any depth. A typo or a field from a newer version fails loudly.
- **Allow-lists, not deny-lists**: network names, egress destinations, LLM paths and capabilities are checked against what is allowed.

## Consequences

- Data in the work folder cannot change what the agent can reach.
- The user's environment is trusted; this is listed in the README as not protected.
- Some conveniences (setting a profile from an environment variable) are not offered.
