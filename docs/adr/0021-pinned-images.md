# 0021. Images are built from pinned sources

- Status: Accepted
- Date: 2026-12-06

## Context

moatly builds its images (`localhost/moatly-agent`, `localhost/moatly-llm`, `localhost/moatly-proxy`) on the user's machine, from definitions embedded in the binary. If what they download can change under the same definition, the user runs something nobody reviewed.

## Decision

- **Everything is installed at build time.**
- **Downloaded binaries are pinned by version and SHA256.** The agent comes from a versioned release, not a moving tag such as `stable`. The version is fixed inside the build, not a build argument.
- **Base images are pinned by digest**: each `FROM` names a tag (for people) and the `sha256` digest of its multi-architecture manifest list. To update one, change both.
- **The agent image builds for amd64 and arm64.** The URL and SHA256 of each binary are fixed per architecture, chosen from `TARGETARCH` (or `uname -m`), and the build stops on any other architecture.
- **Images are rebuilt only when their definition changes**: each image carries a label with a hash of its definition, and relay containers a hash of their run arguments.

## Consequences

- The same moatly version builds the same images.
- Updating the agent or a base image is a deliberate change to the definition.
- amd64 images are verified less than arm64 ones; this is a known limit.
