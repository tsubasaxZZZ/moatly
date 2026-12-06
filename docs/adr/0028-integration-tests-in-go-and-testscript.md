# 0028. Integration tests in Go and testscript

- Status: Accepted
- Date: 2026-12-06

## Context

The integration tests were three bash scripts (`tests/net.sh`, `tests/agent.sh`, `tests/workdir.sh`) with their own helpers: a runtime shim, a way to run several checks in one start of moatly, and a wrapper that timed each section. They had to run on the bash 3.2 that ships with macOS, so quoting, arrays and string handling were done with care and were hard to read and review. The helpers needed tests of their own, failures were reported as text that had to be read by eye, and the scripts were the only part of the project not written in Go.

## Decision

- The integration tests are Go tests in `tests/integration/`, behind the build tag `integration`. `make integration` and `make integration-docker` keep their names and meaning; they run `go test -tags integration`. The tests build moatly themselves.
- Checks that start moatly and look at the result are [testscript](https://pkg.go.dev/github.com/rogpeppe/go-internal/testscript) files (`testdata/agent.txtar`, `testdata/workdir.txtar`). Each check is marked with a `# item:` line, or is a `batch add` line.
- Checks that follow containers, networks and several running agents across sections (`net_test.go`) are plain Go tests: each section and each check is a subtest. testscript is a poor fit there: it cannot send SIGTERM to a background command, and most checks inspect the runtime rather than run moatly.
- Several read-only checks still run in one start of moatly (the `Batch` type), with one result per check. It is unit-tested with the other Go tests.
- No check was dropped or weakened in the move: each check of the shell scripts maps to one check with the same name.
- `make vet` also vets with `-tags integration`, so the integration tests must compile in `make check` even though they are not run there.

## Consequences

- The tests are in one language, with the Go toolchain's reporting: `go test -v` shows each check and how long each section took, and `-run` selects a part.
- The test helpers in bash (`tests/runtime.sh`, `tests/batch.sh`, `tests/timed.sh` and their tests) are gone.
- A new test dependency, `github.com/rogpeppe/go-internal`, pinned in `go.mod`. It is used only by the tests.
- Readers need to know the testscript language for two of the files.

## Alternatives considered

- Keep the bash scripts. Rejected for the reasons in Context.
- Everything as plain Go tests. Possible, but checks that run moatly and compare its output read more clearly as scripts.
- Everything in testscript. Rejected for the network test, as above.
