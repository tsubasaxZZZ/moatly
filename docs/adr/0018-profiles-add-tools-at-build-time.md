# 0018. Profiles add tools at build time

- Status: Accepted
- Date: 2026-12-05

## Context

Different kinds of work need different tools in the agent. The agent cannot download anything at run time ([0004](0004-internal-network-with-no-route-out.md)), and the image is read-only. The base image should stay small and general, so that moatly is useful with no profile at all.

## Decision

- The base agent image has the agent plus general tools (`python3`, `jq`, `ripgrep`, `git`, `less`, `findutils`, `tar`, `bzip2`, `gzip`, `file`, `procps`, `curl`). Tools for a particular kind of work go into profiles; an example profile is shipped under `examples/profiles/`, and users copy it into their profiles folder.
- A profile can add:
  - `packages`: distribution packages;
  - `tools`: binaries pinned per architecture, with `name`, `bin` (the path inside an archive; omitted for a single binary) and `amd64` / `arm64` entries, each with an `https` `url` and a `sha256`. URL templates are not used: each URL is written out, so what is downloaded is exactly what was reviewed;
  - `containerfile`: an escape hatch, which must start with `ARG BASE` and `FROM ${BASE}`.
- **Downloads happen only at build time, outside the sandbox.** The build checks each download against its SHA256 and stops on a mismatch, or when the architecture being built has no entry.
- Fields are checked on load (names, paths without `..`, package names that cannot be options). Two enabled profiles with a tool of the same name but different downloads are refused.
- **One extra image per set of enabled profiles**: packages, then tools, then containerfiles are layered on the base image, tagged `localhost/moatly-agent:<hash>` and reused.
- **The agent never runs as root**: it is always started with `--user 1000:1000`, so `USER root` in a containerfile affects only the build.

## Consequences

- Tools are added without opening the network at run time.
- `packages` and `containerfile` are not pinned the way `tools` are, and a containerfile runs any command with network access during the build. Enabling a profile means trusting it like a program you install; this is documented.
- Profile images pile up; see [0022](0022-image-cleanup.md).
