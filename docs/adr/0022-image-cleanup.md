# 0022. Unused images are cleaned up

- Status: Accepted
- Date: 2026-12-06

## Context

Each set of profile tools gets its own image ([0018](0018-profiles-add-tools-at-build-time.md)), and rebuilt images leave untagged layers. Without cleanup they fill the disk. Cleanup must never touch images that are not moatly's, or that are in use.

## Decision

- Each launch records when it used its profile image in `<data dir>/images.json`.
- When an agent exits, moatly removes, inside the same lock as the rest of the cleanup ([0023](0023-leases-cleanup-and-orphaned-agents.md)), profile images not used for **14 days** and untagged moatly images. The 14 days are a constant, not a setting. An image without a record is counted from the day it is first seen, so nothing is removed at once.
- `moatly down --images` removes every moatly image no running agent uses, including the base images; the next launch rebuilds them. `--dry-run` only lists.
- **An moatly image is recognized by both its label and its name**: it carries the `moatly.hash` label and its name starts with `localhost/moatly-`, or it has no name. An image someone builds from an moatly image inherits the label but has another name, so it is left alone.
- Images in use by an moatly container are never removed. A cleanup failure prints one warning and does not change the agent's exit code.

## Consequences

- Disk use stays bounded without user action.
- A profile set unused for two weeks is rebuilt on its next use, which needs the internet.
