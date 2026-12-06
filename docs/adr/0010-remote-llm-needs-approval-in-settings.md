# 0010. An LLM outside the machine needs approval in the settings file

- Status: Accepted
- Date: 2026-12-05

## Context

An LLM that is not on this machine receives the user's data. Pointing moatly at one must be a deliberate choice by the user, and must not be possible by setting an environment variable or by anything the agent can influence.

## Decision

- An LLM whose host is not `localhost`, `127.0.0.1` or `::1` is "outside". Names are not resolved to decide this, so `localhost.example.com` counts as outside.
- moatly refuses to start with an outside LLM unless `llm.remote_approved` in the settings file is exactly the same URL as `llm.url`.
- `remote_approved` can be set only in the settings file, not by an environment variable, so pointing `MOATLY_LLM_URL` at an outside server is not enough to send data there.
- A person writes `remote_approved`; `moatly login` does not set it, and an AI agent setting moatly up must ask the person first.
- The host of `llm.url` must be a DNS name or an IP address, and its path may contain only letters, digits and `/ . _ ~ -`, so it reaches the relay's settings unchanged.

## Consequences

- Sending data to a remote LLM always needs an explicit line in the user's own settings file, naming that exact URL.
- Changing the URL makes the approval stop matching, so the user must approve again.
- What the remote LLM does with the data is outside moatly's control.
