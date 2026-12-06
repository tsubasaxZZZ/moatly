# 0007. The LLM relay is an nginx allow-list

- Status: Superseded by [0008](0008-go-llm-relay-one-per-upstream.md)
- Date: 2026-12-05

## Context

The agent must reach the LLM, but the LLM server's API also has endpoints that pull, push, create or delete models, and the relay must not become a general proxy.

## Decision

- One relay container, `moatly-llm`, based on nginx, shared by all launches.
- It lets through only the inference APIs (`/v1/models`, `/v1/chat/completions`, and for Ollama `/api/version`, `/api/tags`, `/api/show`, `/api/chat`), each with only its HTTP method. Everything else gets 403.
- The relay alone holds the API key and adds it to requests.

## Consequences

- Model management and general proxying were blocked.
- The relay did not look at request bodies. The agent could name any model, including a cloud model offered by the same server, and could ask a server that fetches URLs named in a request to fetch from outside. Both are ways out.
- A launch with other LLM settings recreated the single relay and reconnected it to every network, so running agents' data could go to another LLM.
- The URL path of the LLM was written into the nginx configuration, so its characters had to be limited.
