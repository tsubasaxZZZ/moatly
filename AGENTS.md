# AGENTS.md

Rules for everyone who works on this repository: human contributors and AI coding agents (Claude Code, Codex, Cursor and others).
For the design and the reasons behind it, see [docs/design.md](docs/design.md).

## Test-driven development (required)

All code is written test-first, in short cycles:

1. **Write a test list.** List the behaviors to build and the things to check, as small items. Add to the list whenever you notice something new while working.
2. **Red: pick one item and write one failing test.** Run it and confirm that it fails **for the reason you expect** (not, for example, because of a typo or a compile error).
3. **Green: write the smallest code that makes the test pass.** Returning a hard-coded value is fine. If you are unsure how to generalize, add a second example (triangulation) and let it drive the general code.
4. **Refactor.** With all tests passing, remove duplication and make the intent clear.
5. Go back to step 2. **Keep each cycle small** (minutes, not hours).

Rules:

- **Do not write production code before a failing test.** Do not add or change production code unless a failing test asks for it.
- Do not weaken, skip or delete a test to make it pass. If a test fails, fix the cause.
- To fix a bug, first write a failing test that reproduces it.
- Tests check behavior, not implementation details. A test's name says what should happen.
- Commit only when all tests pass (Green).

### Kinds of tests

| Kind | Where | How to run |
|---|---|---|
| Go unit tests | `*_test.go` in each package | `go test ./...` |
| The installer's test (no network, no runtime) | `tests/install.sh` | `tests/install.sh` |
| Integration tests (containers and networks) | `tests/integration/` (build tag `integration`): `net_test.go` and the testscript files in `testdata/` (`agent`, `workdir`, `mcp`, `oauth`, `tls`, `otel`) | `make integration` (Podman) or `make integration-docker` (Docker). The tests build moatly themselves |

`make check` runs `go vet ./...` (also with `-tags integration`, so the integration tests must compile), the Go unit tests and `tests/install.sh`; CI runs it on every pull request. Separately, CI runs the integration tests with Podman in a Fedora 45 VM (`.github/workflows/integration.yml`), but not on macOS, so run them on your Mac when you change the sandbox.

Anything that touches the outside world, such as the container runtime, sits behind an interface so that unit tests can use a fake. The real thing is checked by the integration tests in `tests/integration/`.

## Design

- Agree on the design before building it.
- Find the root cause before fixing a problem. Do not try several speculative fixes.

## Principles (do not break these)

- **Data leaves only through the ways out the user allows.** The agent runs on a network with no route out, and every way out goes through an allow-list.
- **Secrets never enter the agent's container.** Tokens and API keys are held only by the relay containers that need them (such as `moatly-llm`).
- **Agents that develop moatly do not read user data or handle secrets either.** A person puts secrets in place (with `moatly login llm` in their own terminal) and approves any LLM outside the machine.

## Environment

- Shell scripts must also run on the bash 3.2 that ships with macOS (no associative arrays or other bash 4+ features).
- If you use Python, use [uv](https://docs.astral.sh/uv/). Do not install packages into the global environment with `pip install`.
