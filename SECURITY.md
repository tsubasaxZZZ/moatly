# Security policy

## Reporting a vulnerability

**Do not open a public issue for a vulnerability.** Report it privately through GitHub's private vulnerability reporting:

1. Go to the [Security tab](https://github.com/tsubasaxZZZ/moatly/security) of this repository.
2. Click **Report a vulnerability** (or open [the form](https://github.com/tsubasaxZZZ/moatly/security/advisories/new) directly).

The report stays private between you and the maintainers until a fix is released. We will reply in the report, agree on a fix and a date to publish it, and credit you in the advisory unless you ask us not to.

## What is in scope

| Area | Examples |
|---|---|
| The sandbox | The agent reaches a destination that is not allowed (the internet, the host, the LANs around it, another agent's network); the agent writes outside its work folder or to a folder mounted read-only; files in the work folder change how the sandbox is built. |
| Secrets | An API key or token reaches the agent's container, a container label, a log or the image; a relay hands the key to a destination other than the one it was set up for. |
| `install.sh` | The installer runs something it did not download and check, installs an archive whose SHA-256 does not match `checksums.txt`, or uses `sudo`. |
| Releases | The archives, `checksums.txt` or the Homebrew formula published for a release do not match the source they were built from. |

Only the latest release and the `main` branch are supported. Fixes are not backported.

## What is not in scope

- What the README lists under [What moatly does not protect against](README.md#what-moatly-does-not-protect-against), and the [Known limits](docs/design.md#known-limits) in the design document, unless you find a way to go further than what they describe.
- Vulnerabilities in Podman, Docker, the Linux kernel, the LLM or the agent itself. Report those to their own projects. If moatly uses one of them in a way that makes the problem worse, that is in scope.

## What to put in a report

- What the problem lets someone do, and which of the areas above it touches.
- The moatly version (the release, or the commit you built from), the OS and its version, the container runtime and its version (`podman version` or `docker version`), and the agent and LLM settings you used (`moatly config`, with any keys removed).
- Steps to reproduce it, as short as you can make them. A script or a profile that shows the problem is the most helpful.
- What you expected, and what happened instead.
- If you have one, an idea for the fix.

Do not include real secrets or other people's data in the report.
