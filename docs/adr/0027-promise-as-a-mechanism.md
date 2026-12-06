# 0027. State the promise as a mechanism, and list what is not protected

- Status: Accepted
- Date: 2026-12-06

## Context

An early tagline promised that the user's data never leaves and the machine stays safe. That is more than moatly can guarantee: the agent can send anything it reads to the LLM and to allowed destinations, `--rw` lets it change files that later run on the host, an allowed name can share addresses with other sites, the history keeps copies of the data, profiles run code at build time, and the runtime or kernel can have holes. A security tool that overpromises leads users to rely on it where they should not.

## Decision

- The first line of `moatly --help` and of the README describes the mechanism and its conditions: "moatly runs an AI agent in a container with no route out: the only ways out are the LLM and the destinations you allow." Absolute words such as "never" and "safe" are not used in the help text, and a test keeps them out.
- The README has a section, "What moatly does not protect against", listing the limits above. docs/design.md lists the limits of how the sandbox is built under "Known limits".
- The README does not state counts of test results; whether a runtime is supported is decided by whether the integration tests pass ([0003](0003-supported-runtimes-and-version-floors.md)).

## Consequences

- Users can judge whether moatly fits their data before relying on it.
- The tagline is less catchy.
- Every new way out, and every new limit, must be added to that section.
