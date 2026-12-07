# 0031. With `--rw`, `.git` stays read-only; other files that run later are documented

- Status: Accepted
- Date: 2026-12-07

## Context

With `--rw`, the agent can write to the work folder ([0015](0015-the-work-folder-mount.md)). An agent that has been manipulated, for example by text in a file it read, can use that to plant code that later runs on the host, outside the sandbox. Many files can do this, but they differ in three ways:

- **Does the change show in `git diff`?** Changes to `.git/hooks/*` and `.git/config` (`core.fsmonitor`, `core.pager`, `core.hooksPath` and others) do not. A `Makefile`, `.envrc`, the scripts in `package.json`, `.vscode/tasks.json` or the source code do.
- **Does it run on everyday git commands alone?** A hook or `core.fsmonitor` runs when the person types `git status`, `git log` or `git commit` to look at what the agent did, before they have read any of it. A `Makefile` or a test runs only when the person builds or tests.
- **Does the agent need to write it?** An agent that edits code must write source files and build files. It does not need to write `.git` to do its work.

`.git` is the only place that is on the wrong side of all three: the change is hidden from review, it runs during review, and the agent does not need it.

## Decision

- **With `--rw`, if the work folder has a `.git` directly at its top, moatly mounts it read-only on top of `/work`** (`/work` stays writable, `/work/.git` is read-only). The mount comes after `/work`, so it is not hidden by it.
  - If `.git` is a folder, the folder is mounted. If it is a file (the `gitdir:` file of a git worktree), the file is mounted, so the agent cannot point it at a fake git folder inside `/work`.
  - If `.git` is a symbolic link (or another special file), moatly does not start with `--rw`, because it cannot tell what the link points to. The error says why and how to go on: run without `--rw`, replace the link with what it points to, or use a copy.
  - moatly reads `.git` with `lstat` before planning; the plan itself does not touch the file system.
- Without `--rw`, nothing changes: the whole of `/work` is read-only.
- The extra mount gets the same SELinux relabel as `/work` on Podman (`relabel=shared`). It works on Podman (macOS, rootless Linux) and Docker.
- **There is no setting to turn this off.** An agent cannot run `git commit` with `--rw`; the person commits after review.
- **Everything else is documented, not blocked**, in "What moatly does not protect against" in the README: files that show in `git diff` and run later (source code, `Makefile`, `.envrc`, `package.json` scripts, `.vscode/tasks.json`), a `.git` further down in the work folder (a nested repository), and a `.git` that the agent creates. The README advises using `--rw` in an empty folder for results or in a copy, and reviewing `git diff` and `git status` before using the result.

## Consequences

- The person can safely type `git status` and `git diff` to review an `--rw` run. Inside the sandbox, the agent can still read the repository with git (`git status` works).
- Agents that commit their own work cannot do so with `--rw`.
- A git worktree whose `.git` file points outside the work folder still cannot be read with git inside the sandbox, because the real git folder is not mounted. This is unchanged.
- A work folder whose `.git` is a symbolic link cannot be used with `--rw`.

## Alternatives considered

- **Also find and mount every `.git` below the work folder.** Walking a large tree on every start is slow, and it still would not stop a `.git` that the agent creates during the run, which no mount can prevent. Nested and new repositories show in the parent's `git status` as untracked folders, so the person can see them.
- **Block `Makefile`, `.envrc` and similar files too.** The list has no end, the agent often needs to edit them, and their changes show in `git diff`.
- **Mount only `.git/hooks` and `.git/config` read-only.** Other parts of `.git` can also change what git does or shows (for example `info/exclude` hides new files from `git status`), and the list would need to follow git releases.
- **A setting to allow writing `.git`.** It would be a way to widen the sandbox for little gain; committing after review is the intended flow.
