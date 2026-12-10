---
name: moatly-setup
description: Install and set up moatly (runs an AI agent in a container with no route out except the LLM and the destinations you allow), check it with moatly doctor, and fix what moatly doctor reports. Use when the person asks to install moatly, set up moatly, get moatly working, or fix the results of `moatly doctor`.
---

# Set up moatly

The full guide is `docs/setup-for-agents.md` in the moatly repository: [`../../docs/setup-for-agents.md`](../../docs/setup-for-agents.md) from this file, or <https://github.com/tsubasaxZZZ/moatly/blob/main/docs/setup-for-agents.md>.
**Read it before you start, and follow it.** It has the exact checks, commands and tables for each step. This skill is only the summary; when they differ, the guide wins.

## Rules

moatly keeps data and secrets away from AI agents. You follow the same idea.

1. **Never handle API keys or tokens.** Do not ask for a key, and do not read, write, copy or print one. If the LLM needs a key, ask the person to run `moatly login llm` in their own terminal. It refuses input that does not come from a terminal, so do not run it or pipe into it.
2. **Never approve an LLM outside this machine.** Do not write `llm.remote_approved` (or an `llm.url` on another machine), `llm.ca_file` (which CA to trust is the person's decision) or `llm.insecure_skip_verify`. The person writes them.
3. **Ask the person first** before you: use `sudo`; install anything; create the Podman VM; start a large download (such as `ollama pull`); create or change files in `~/.config/moatly/`; enable a profile; change shell startup files or `PATH` for good. Say what the command does, what it changes, and how long or big it is, then wait.
4. **Do not open or read the person's data folders.** Test moatly only in a new, empty temporary folder.
5. **Do not run a fix that `moatly doctor` marks `needs_human: true`.** Show it to the person.

## Steps

1. **OS and architecture** (`uname -s`, `uname -m`). macOS on Apple silicon is verified. Intel Macs and Linux are unverified: tell the person and continue only if they agree. Anything else: stop.
2. **Podman or Docker Desktop** (Docker Engine 28 or later). If one is installed, use it; do not install the other. If neither is, recommend Podman: on macOS a running, rootful Podman VM. Installing anything or creating the VM needs the person's OK; starting a stopped VM or Docker Desktop does not.
3. **The LLM.** By default, a local Ollama with `qwen3-coder:30b` (about 18 GB). Installing, starting the service and pulling the model all need the person's OK. Do not change an LLM the person already set.
4. **Install moatly** if `command -v moatly` finds nothing: the install script, Homebrew, or from source (see the guide). Ask first. The script and Homebrew work only after the first release; if they fail, build from source.
5. **Run `moatly doctor --json`** and repeat until `"ok": true`. Run a `fix` yourself only when `needs_human` is `false`; show every `needs_human: true` check (`id`, `detail`, `fix`) to the person.
6. **Try it in an empty temporary folder.** Tell the person first that the first run builds the images and can take several minutes. Then:

   ```sh
   tmp="$(mktemp -d)" && cd "$tmp" && moatly --shell -c 'echo ok'   # expected: ok
   ```

   Remove the temporary folder afterwards; remove its session folder only if the person agrees.
7. **Report to the person:** what you installed or started (with versions), what you asked them to do and whether it is done, and what is left (the exact command or failing `moatly doctor` check). Then tell them to `cd` into the folder they want the agent to see and run `moatly` (read-only) or `moatly --rw`.

If something is not covered by the guide, stop and show the person the command you ran and its output.
