# 0032. TLS for an LLM with a private CA or a self-signed certificate

- Status: Accepted
- Date: 2026-12-10

## Context

The back LLM relay checks the certificate of an `https` LLM against the CA list of its distroless image ([0008](0008-go-llm-relay-one-per-upstream.md)). Some LLMs present a certificate that this list does not trust: a server inside a company whose certificates come from the company's own CA, or a self-signed server at home. The host often trusts them (through the macOS keychain, for example), so `moatly doctor` passes, but every request from the agent fails with 502 and `x509: certificate signed by unknown authority` in the relay's log.

Neither answer below adds a way out of the sandbox. What is at stake is the guarantee that the server that receives the data is the one that `llm.remote_approved` names ([0010](0010-remote-llm-needs-approval-in-settings.md)): the approval is for a name, and the certificate check is what ties the name to a server. Trusting one more CA keeps that guarantee, as far as that CA is trusted. Turning the check off removes it: whoever can get onto the path to the server (with a spoofed DNS answer, or a machine in the middle) receives what the agent sends and the API key that the relay adds.

## Decision

There are two settings. Both are for the LLM only, both are written by a person in the settings file, and they cannot be written together.

### `llm.ca_file`: trust one more CA (the first choice)

- **`llm.ca_file`** names a PEM file with one or more CA certificates. The certificate of the LLM is checked against the usual CA list **and** these certificates. The check stays on.
- **The path** is absolute, or relative to the folder of the settings file (the same idea as `containerfile` in a profile). `~` is not expanded; moatly refuses such a path instead of looking for a folder named `~`.
- **moatly does not start** if the file is missing, cannot be read, has no PEM certificate, or is not a regular file. A symbolic link is refused, the same as for the API key ([0014](0014-api-key-in-a-folder-mount.md)). `moatly doctor` reports the same problems on the `llm` line, as something a person fixes.
- **The relay gets a copy, through a read-only folder mount.** moatly reads the file at start and writes the content to `<data dir>/llm-ca/<SHA-256 of the content>/ca.pem` (folders 0700, file 0600), then mounts that folder read-only into the back relay only, the same way as the API key. The relay reads it once when it starts (`LLM_CA_FILE`). The person's own file is not mounted, for three reasons: what moatly checked and hashed is exactly what the relay reads; on macOS a Podman machine sees only the home folder, so a CA under `/etc` would not be visible; and Podman's `relabel=shared` would change the SELinux label of the person's file.
- **The agent's container does not get the CA.** A CA certificate is not a secret, but the agent has no use for it.
- **The content is part of the relay's identity.** `Relay.Hash()` adds a line `ca:<SHA-256 of the content>`, so a changed CA file means a different relay. Without `ca_file` the hash is the same as before, so running relays keep their names.
- **It is visible, without a warning.** `moatly config` shows the path, and `moatly doctor` says on the `llm` line that the CA is trusted in addition. There is no warning, because the check is still made.

### `llm.insecure_skip_verify`: turn the check off (the last resort)

- **`llm.insecure_skip_verify: true`** turns off the certificate check of the LLM. It is `false` unless written. It is for a server that has no CA file to give, such as a self-signed one.
- **It is part of the relay's identity.** `Relay.Hash()` adds a line `insecure`, so a relay that checks certificates and one that does not are never the same container.
- **It is visible, with a warning.** moatly prints a warning on every start, the back relay logs a warning when it starts, `moatly doctor` adds a warning to the `llm` line (still ✓, because the person chose it), and `moatly config` shows the value and where it comes from.

### For both

- **Only in the settings file, written by a person.** Neither can be set with an environment variable ([0017](0017-only-the-user-widens-the-sandbox.md)). `moatly doctor` and the setup guides for AI agents say that an AI agent must not write them, the same as `remote_approved`: which CA to trust, and whether to check at all, decide who can receive the data.
- **Only for an `https` `llm.url`.** With `http`, there is no certificate to check, so moatly refuses the settings instead of accepting a field that does nothing.
- **Not both.** A settings file with `ca_file` and `insecure_skip_verify: true` is an error. With the check off, the CA would do nothing, and moatly cannot tell which one the person meant; the setting that removes the check must not win silently.
- **The same check everywhere moatly talks to the LLM.** The back relay, the start-up check for Ollama (`/api/version`) and `moatly doctor` (`/api/version` and the model list) all use the same setting. Otherwise moatly would refuse to start with such an LLM before the relay is even used. On the host, the extra CA is added to the host's CA list; in the relay, to the image's list.
- **They apply to the LLM only.** The relays for outside MCP servers still check certificates against the image's list.

## Consequences

- An LLM with a certificate from a private CA can be used with the check on. A self-signed one can be used with the check off.
- With `ca_file`, whoever holds that CA's key can issue a certificate that the relay accepts for the approved name. That is the usual meaning of trusting a CA, and it is why a person chooses the file.
- A CA file in a folder that an agent can write to (a work folder with `--rw`) could be replaced by the agent before the next start. The README tells the person to keep it elsewhere; next to the settings file is safe, because moatly never shows that folder to an agent.
- With `insecure_skip_verify`, `remote_approved` no longer guarantees who receives the data and the API key. The README says so where it describes the setting.
- Each CA content that was used leaves a small folder under `<data dir>/llm-ca/`. moatly does not remove old ones, because a relay of another running moatly may still mount them.
- The back relay has two more environment variables. It refuses to start if `LLM_INSECURE_SKIP_VERIFY` is not `1`, `0` or empty (so a value such as `true` is not silently read as "check"), if both are set, or if the CA file has no certificate.
- The relay still uses only the standard library (`crypto/x509`, `crypto/tls`).

## Alternatives considered

- **Only the switch that turns the check off.** This was the first version of this decision. It left a company CA, the most common case, with no way to keep the check.
- **Mount the person's CA file itself into the relay.** Rejected for the three reasons given above (what is checked is what is read, the Podman machine's view of the host, SELinux labels).
- **Pin the server's certificate fingerprint.** Works for self-signed servers without a CA and still identifies the server, but has to be updated whenever the server renews its certificate.
- **Allow them through an environment variable too.** Anything that can set the environment (a script, a shell startup file written by an agent) could then change whom moatly trusts without the person editing their settings file.
- **The same settings for the relays of outside MCP servers.** Not until someone needs it.
