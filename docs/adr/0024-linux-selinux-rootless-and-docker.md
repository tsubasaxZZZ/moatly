# 0024. Linux: SELinux relabeling, rootless user mapping, and no Docker on Linux

- Status: Accepted
- Date: 2026-12-06

## Context

On Linux hosts with SELinux enforcing and rootless Podman, the agent could not read the work folder: the files are labeled `user_home_t` (or `user_tmp_t`) and the container runs as `container_t`. With rootless Podman, the agent's UID 1000 is also a subordinate UID on the host, which cannot enter the session folders (mode 0700) or write to `/work` with `--rw`.

## Decision

- **With Podman, every bind mount is relabeled with the shared SELinux label** (`relabel=shared`, the same as `:z`). moatly does not turn SELinux off for the container (`label=disable`). The private label (`:Z`) is not used, because the same host path can be mounted by several containers at once (two runs in the same folder, one relay for several runs), and a private label belongs to the last container that mounted it. moatly does not restore the old labels.
- **With a local rootless Podman, the agent's container maps the host user to the agent's UID** (`--userns=keep-id:uid=1000,gid=1000`). moatly reads `podman info` on each run and adds this only when Podman is rootless and not remote. The rootful Podman machine on macOS, Docker, and the relay and proxy containers are unchanged. Capabilities, `no-new-privileges` and SELinux stay as they are.
- **Docker on Linux is not supported.** Docker's `--mount` has no relabel option, so with SELinux the agent may not read the work folder, and the relay cannot reach an LLM on the host's `127.0.0.1`. Docker Desktop on macOS stays supported.

## Consequences

- moatly works with SELinux enforcing, without weakening it.
- Relabeling changes the labels of the user's folders and is not undone; a folder shared with other confined services may need its label restored by hand.
- Linux users need rootless or rootful Podman, not Docker.

## Alternatives considered

- **`label=disable`.** Works everywhere, but turns off one of the layers that protect the host.
- **Private labels (`:Z`).** Stricter, but breaks concurrent runs and the shared relay.
