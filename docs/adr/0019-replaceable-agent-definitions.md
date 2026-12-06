# 0019. Agents are replaceable YAML definitions that cannot widen the sandbox

- Status: Accepted
- Date: 2026-12-05

## Context

moatly should not be tied to one agent. Users will want to run other agents, or adjust the built-in one, without changing moatly's code and without being able to change the sandbox by doing so.

## Decision

- Each agent is a YAML definition with only `name`, `command`, `config` (a path and a template), `env` and `state`. goose is the built-in agent.
- **A definition has no fields for networks, permissions or mounts**, and unknown fields are refused at any depth. `config.path` and `state` must be clean absolute paths under `/home/agent/`.
- Because a definition cannot widen the sandbox, a user definition with the same name as a built-in one replaces it.
- Templates get only the mode (`ollama` or `openai`), the relay's URL, the model and the context length, never secrets. An `env` variable whose template result is empty is not passed, so a definition can set a variable in one mode only.
- Arguments after the agent name are appended to the definition's command (`moatly goose --resume` runs `goose session --resume`). Flags for moatly go before the agent name.
- The names of moatly's subcommands (`doctor`, `down`, `login`, `logout`, `config`) are reserved and cannot be agent names.

## Consequences

- New agents can be added with a file, as long as their program is in the image (built in or added by a profile).
- Agents that need settings beyond these fields cannot be configured through a definition.
