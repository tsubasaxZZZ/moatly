# 0008. A Go LLM relay that fixes the model and refuses fetching inputs, one per upstream

- Status: Accepted
- Date: 2026-12-06
- Supersedes: [0007](0007-llm-relay-as-an-nginx-allow-list.md)

## Context

The nginx relay of [0007](0007-llm-relay-as-an-nginx-allow-list.md) checked only paths and methods. Two ways out remained: the agent could pick any model the server offers, and it could ask the server to fetch something from outside. A single shared relay could also be moved to another LLM under running agents.

## Decision

- The relay is a small Go program that uses only the standard library. It looks at what the agent sends, never at what the LLM answers.
- **Paths and methods** are allow-listed as before; everything else gets 403, and the query string is not forwarded.
- **The model is fixed.** In `/v1/chat/completions`, `/api/chat` and `/api/show`, the relay sets `model` (and `name`) to the configured model. It replaces the value rather than refusing, so an agent that names the same model differently keeps working. A body that is not one JSON object gets 400.
- **The LLM server is not asked to fetch anything.** Refused with 400: `image_url` that is not a `data:` URL; content part types other than `text`, `image_url`, `input_audio` and `refusal`; `web_search_options` and `plugins`; `models` (a fallback list would bypass the fixed model); `tools` whose `type` is not `function`.
- Only `Content-Type` and `Accept` are forwarded from the agent. The relay sets the upstream `Host`, asks for an uncompressed answer, drops any `Authorization` the agent sends and adds its own.
- The body is limited to 50 MB. Streaming answers are passed on as they arrive. An `https` upstream must present a certificate trusted by the system's CA list.
- The log has one line per request (method, path, status and, if refused, the reason), never a body or the key.
- **One relay per LLM**, `moatly-llm-<llm>`, where `<llm>` is the first 12 hex digits of the SHA-256 of the mode, upstream, `Host`, path prefix and model. The API key is not part of it. A launch with other LLM settings gets another relay and never changes where running agents send their data. On each internal network the relay has the alias `moatly-llm`.
- The image is built in two stages: a pinned Go image compiles it, and the result runs on a pinned distroless base with CA certificates and no shell, with no capabilities.

## Consequences

- The model the user configured is the model that receives the data.
- Known request fields that make a server fetch from outside are blocked. A server that fetches on its own through other fields, or through the model itself, is not covered; this is a known limit.
- The relay is now moatly's own code to maintain, with its own tests.
- See [0009](0009-split-the-llm-relay-in-two.md) for how the relay reaches the LLM.

## Alternatives considered

- **Keep nginx and add body checks.** Inspecting and rewriting JSON bodies in nginx configuration is hard to get right and to test.
- **Refuse a request that names another model.** Breaks agents that spell the same model differently, with no gain in safety.
