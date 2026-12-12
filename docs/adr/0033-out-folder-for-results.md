# 0033. `--out`: a writable folder for results, with the work folder kept read-only

- Status: Accepted
- Date: 2026-12-12

## Context

The work folder is read-only by default ([0015](0015-the-work-folder-mount.md)). To keep what the agent finds, such as notes on a support case, the only way was `--rw`, which also makes the data writable: the agent could change or delete the customer's files, and plant files that later run on the host ([0031](0031-git-read-only-with-rw.md)). The README already advised using `--rw` in an empty folder for results, but then the agent cannot see the data, because it sees only the folder it was started in.

## Decision

- **`--out <folder>` mounts that folder writable at `/out`.** `/work` stays read-only unless `--rw` is also given. The two can be combined.
- **It is a command-line flag only**, not a setting: the folder changes with each case.
- **The folder must already exist.** moatly does not create it, so that a mistyped path does not create a folder somewhere unexpected. The error shows the `mkdir -p` to run.
- A relative path is taken from the folder moatly is started in. The path is resolved through symbolic links before planning, like the work folder, and must be a folder.
- **The same folders are refused as for the work folder**: the home folder, `/`, any folder above the home folder, and a folder that is, is inside, or contains moatly's settings or data folder.
- **The folder must not overlap the work folder** (the same folder, inside it or containing it). A folder that contains the work folder would make the data writable, the same as `--rw`. A folder inside it would be less harmful, but one simple rule is easier to check, as with nested state paths ([0016](0016-writable-places-history-and-state.md)).
- **A `.git` at the top of the folder is mounted read-only on top of `/out`**, for the same reasons and with the same rules as `/work/.git` with `--rw` (0031): a folder or a file is mounted, a symbolic link or another special file stops moatly. The error tells the user to use another folder for `--out`.
- **The agent is not told where `/out` is**, not even through an environment variable. The user tells it in the prompt.
- Without `--out`, `/out` does not exist in the container.

## Consequences

- The data can stay read-only while the agent keeps its results. The advice in the README changes from "use `--rw` in an empty folder" to "use `--out`".
- Files in the out folder can still run on the host later, if the user runs them; this is documented in "What moatly does not protect against", like the files changed with `--rw`.
- The agent can read everything that is already in the out folder. Users should give it a folder just for the results.

## Alternatives considered

- **Create the folder if it does not exist.** Convenient, but a typo would silently create a folder in the wrong place, and resolving symbolic links of a path that does not exist yet is harder to get right.
- **Allow a folder inside the work folder** (such as `--out ./notes`). The agent would then be able to plant files inside the data folder, which is what `--out` is meant to avoid.
- **Set `MOATLY_OUT=/out` for the agent.** Agent definitions could use it, but none needs it yet; it can be added later without changing the mount.
- **A setting for the out folder.** It would be the same folder for every case, which defeats its purpose.
