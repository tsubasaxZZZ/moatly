# Contributing to moatly

Thank you for helping. Bug reports, fixes and new features are all welcome.

- **Security problems:** do not open a public issue. See [SECURITY.md](SECURITY.md).
- **Bugs and ideas:** open an issue. For a bug, include the moatly version, the OS, the container runtime and its version, and the steps to reproduce it.
- **Larger changes** (the sandbox, how secrets are handled, the command-line interface): open an issue first, so we can agree on the design before you build it. [docs/design.md](docs/design.md) explains the current design and the reasons behind it.
- **Changing the design:** add an Architecture Decision Record in [docs/adr/](docs/adr/README.md) with the change (or mark the one it replaces as superseded). The folder's README has the template.

## How we write code: test first

All code is written test-first, in short red–green–refactor cycles. The rules are in [AGENTS.md](AGENTS.md), and they apply to people and coding agents alike. In short:

- Do not add or change production code without a failing test that asks for it.
- To fix a bug, first write a test that reproduces it.
- Do not weaken, skip or delete a test to make it pass.

A pull request that changes behavior should include the tests that drove the change.

## Running the tests

You need Go (the version in `go.mod`). The integration tests also need Podman or Docker.

```sh
make check               # go vet, the Go unit tests and the install.sh test
make integration         # integration tests with Podman (tests/integration/, go test -tags integration)
make integration-docker  # the same with Docker
make help                # all targets
```

- `make check` needs no container runtime. CI runs it on Ubuntu and macOS for every pull request.
- The integration tests build the real sandbox and check what the agent can and cannot reach. They use a temporary settings file and data folder, so your own settings are not touched, but they do run `moatly down`: stop your own moatly sessions first. See the Development section of the [README](README.md#development) for details.
- The integration tests run with `go test -v`, so each section and check shows how long it took. Checks that start moatly are testscript files (`tests/integration/testdata/*.txtar`); checks that follow containers and networks across several agents are Go tests (`net_test.go`).
- The integration tests start moatly with the LLM on `127.0.0.1:11434` (Ollama) and the default model, `qwen3-coder:30b`. If your Ollama does not have it, set `MOATLY_TEST_LLM_MODEL` to a model it has, such as `MOATLY_TEST_LLM_MODEL=deepseek-r1:8b make integration`. The model is listed but never run, so a small one is enough.
- Images are reused between runs (they are keyed by a hash of the profile, including the path of its Containerfile). To check from a fresh build, run `moatly down --images` first.

### Integration tests in CI

CI (`.github/workflows/integration.yml`) runs `make integration` with rootless Podman inside a Fedora 45 VM, which it starts with KVM on a GitHub-hosted Linux runner. A VM is used because SELinux, rootless Podman as Fedora ships it, and an LLM on `127.0.0.1` behave differently on the runner's own Ubuntu. It runs on pushes to `main`, when started by hand, and on pull requests that change the sandbox (`internal/`, `containers/`, `tests/`, `cmd/`, `go.mod`) or the CI scripts.

- `scripts/ci-image.sh` downloads the pinned Fedora Cloud image and checks the GPG signature of its `CHECKSUM` and its SHA256, every time (the image is cached, the cache is not trusted).
- `scripts/ci-vm.sh` starts the VM, copies the repository into it and runs `scripts/ci-in-vm.sh`, which starts the stand-in Ollama (`tests/fake-ollama.conf`) and runs `make integration`. The container images are built in the VM on every run.

CI cannot run the integration tests on macOS (Podman machine, Docker Desktop): the macOS runners have no nested virtualization. If you change the sandbox, run `make integration` and `make integration-docker` on your Mac, and say in the pull request which ones you ran.
- Shell scripts must also run on the bash 3.2 that ships with macOS.

## Language of comments and test names

Code comments and test names in this repository are currently written in Japanese. Pull requests in English are welcome: write your comments, test names and commit messages in English, and you do not need to translate them into Japanese or match the existing ones. User-facing text (messages, `--help`, the README and docs) is in English.

## Pull requests

- Keep each pull request to one purpose, and each commit green (all tests pass).
- Make sure `make check` passes, and say in the description which integration tests you ran, if any.
- By contributing, you agree that your contribution is licensed under the [Apache License 2.0](LICENSE).
