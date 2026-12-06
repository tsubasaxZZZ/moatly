# 0011. Check the host before starting: doctor and preflight

- Status: Accepted
- Date: 2026-12-06

## Context

Setting moatly up involves a runtime, sometimes a VM, an LLM, a model and maybe an API key. When one of them is missing, the failure used to appear deep inside the agent, where it is hard to understand. People, and AI agents helping them set up, need one command that says what is wrong and how to fix it, without changing anything.

## Decision

- `moatly doctor` checks eight things: `config`, `runtime`, `machine`, `llm`, `model`, `api_key`, `profiles` and `images`. Each is shown as passed, failed or skipped. A failed check has a `fix`, and a fix a person must do (such as anything needing `sudo`, a key, or a decision) is marked `needs_human`. It exits with 1 if there is a problem. It never changes anything.
- `moatly doctor --json` prints `{ok, checks: [{id, status, detail, fix, needs_human}]}` for tools and AI agents.
- **Every start runs a preflight first**: `runtime`, `machine`, `llm`, `model` and `api_key`. If one fails, moatly prints the fix and does not start, before creating anything.
- **Ollama or OpenAI-compatible is detected from the host** by asking `<llm url>/api/version` with a 3-second timeout. If the URL cannot be reached, moatly does not start. Earlier it assumed an OpenAI-compatible API and went on; that only moved the failure into the agent.
- There is no `moatly setup` command. doctor and the setup guide are enough, and moatly does not automate changes to the host.

## Consequences

- Problems are reported before anything is created, with a fix.
- An AI agent can drive setup from the JSON and knows which steps to hand to a person.
- Each start takes a little longer, and an LLM that is down stops moatly instead of starting the agent.
