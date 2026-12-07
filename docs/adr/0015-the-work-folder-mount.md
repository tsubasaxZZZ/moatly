# 0015. The work folder: read-only by default, never the home folder

- Status: Accepted
- Date: 2026-12-05

## Context

moatly shows the agent the folder it is started in. The agent must not see more than that, and by default must not be able to change it: with write access it can change files that later run on the host, such as `.git/hooks` or a `Makefile`.

## Decision

- The current folder is mounted at `/work`, **read-only by default**. `--rw` (or `workdir: rw` in the settings file) makes it writable.
- **moatly refuses to start in the home folder, in `/`, or in any folder above the home folder**, which would show `~/.ssh` and other secrets. There is no option to override this. Earlier, `--force` allowed it; once a work folder overlapping moatly's own folders was refused even with `--force` (below), `--force` no longer worked in the home folder or above, so it was removed.
- **moatly refuses a work folder that is, is inside, or contains its own folders**: the settings folder and the data folder. The agent could read the API key there, and with `--rw` rewrite the settings to widen the next run. Real paths are compared.
- **Paths are resolved through symbolic links before planning**, so a link cannot point the mount at a broader or different folder.
- Some sources and targets are always refused: `/`, runtime sockets, `/proc`, `/sys`, `/dev`, `/etc`, `/run`, `/var/run` and the runtimes' storage. Paths with a comma or control characters are refused, because they could change the meaning of the mount argument.

## Consequences

- Starting moatly in the wrong place fails safely, and the user runs it in a project folder instead.
- With `--rw`, the agent can change files that later run on the host. This is documented as not protected; the user reviews what an `--rw` run changed. ([0031](0031-git-read-only-with-rw.md) later kept `.git` read-only even with `--rw`.)
- There is no way to give the agent the whole home folder.
