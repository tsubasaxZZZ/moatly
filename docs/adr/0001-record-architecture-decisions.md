# 0001. Record architecture decisions

- Status: Accepted
- Date: 2026-12-06

## Context

moatly's design rests on many decisions about the sandbox, secrets and the command line. [docs/design.md](../design.md) describes the current design, but not which choices were made when, what was considered instead, or which earlier choices were replaced. Contributors who want to change the sandbox need that history to avoid undoing a decision without knowing why it was made.

## Decision

- Each significant design decision is recorded as an Architecture Decision Record (ADR) in `docs/adr/`, one file per decision, named `NNNN-<kebab-title>.md`.
- Related small decisions are grouped into one ADR and listed in its Decision section, so that the set stays readable.
- Each ADR has a status, the date of the decision, the context, the decision, its consequences (benefits and trade-offs) and, where useful, the alternatives considered.
- An ADR is not rewritten when a decision changes. It is marked `Superseded by NNNN`, and the new ADR refers back to it. When a change is small, the current ADR may say what it replaced instead.
- ADRs record product design only, not how the work was organized.
- [docs/adr/README.md](README.md) lists every ADR and holds the template.

## Consequences

- The reasons behind the sandbox stay visible after the people who made them move on.
- A change to the design comes with a new or updated ADR (see [CONTRIBUTING.md](../../CONTRIBUTING.md)).
- docs/design.md remains the description of the current design; ADRs are the history and the reasons. The two must be kept consistent.
