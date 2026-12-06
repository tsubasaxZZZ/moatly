# 0005. Egress goes through an allow-list proxy

- Status: Accepted
- Date: 2026-12-05

## Context

Some work needs a few outside destinations, such as a documentation site. Opening the network for them would undo [0004](0004-internal-network-with-no-route-out.md). The destinations must be added one by one, by the user, and checked by something the agent cannot change.

## Decision

- Destinations are added by profiles (`egress:`), enabled only by the user (see [0017](0017-only-the-user-widens-the-sandbox.md)). With no profile enabled, the allow-list is empty and the proxy denies everything.
- The proxy accepts only `CONNECT` to `host:443` entries in its allow-list. Plain HTTP is refused, even for allowed hosts.
- Each entry must be a domain name with port 443. Wildcards, IP addresses, ranges and other ports are refused, so a profile cannot open a wide hole by accident. Entries are lower-cased before profiles are combined.
- The proxy checks the entries again when it starts, and accepts connections only from the subnet of its own internal network, read from the runtime at start.
- The proxy keeps the profile names and destinations as labels, for display only.

## Consequences

- Every way out is listed by name in the user's own files.
- The proxy checks only the name in `CONNECT`; it does not look inside the encrypted connection. Other sites served from the same addresses (such as behind the same CDN) can be reached through an allowed name. This is listed in the README as not protected.
- What the agent sends to an allowed destination is not inspected.
