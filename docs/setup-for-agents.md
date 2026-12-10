# Setting up moatly: a guide for AI agents

This guide is for an AI coding agent (Claude Code, Codex, Cursor or any other) that a person has asked to install moatly.
Follow the steps in order. Each step says how to check it, what to do if something is missing, and whether you must ask the person first.

For Claude Code, the `moatly-setup` skill ([skills/moatly-setup/SKILL.md](../skills/moatly-setup/SKILL.md), installed as a plugin from this repository) is a short summary of this guide; this guide is the one to follow when they differ.

## Rules for the agent doing the setup

moatly exists to keep data and secrets away from AI agents. The agent that sets it up follows the same idea.

1. **Never handle API keys or tokens.** Do not ask the person for a key, and do not read, write, copy or print one. If the LLM needs a key, ask the person to run `moatly login llm` themselves in their own terminal (see [API keys](#if-the-llm-needs-an-api-key)). It saves the key to `<data dir>/llm/key` with mode 0600. `<data dir>` is `$XDG_DATA_HOME/moatly` if `XDG_DATA_HOME` is an absolute path, and `~/.local/share/moatly` otherwise.
2. **Never approve an LLM outside this machine.** Do not write `llm.remote_approved` (or `llm.url` pointing to another machine). The person writes it, because it decides where their data is sent. The same goes for `llm.ca_file` and `llm.insecure_skip_verify`: the first decides which CA is trusted to say that a server is the approved one (a person chooses the CA), and the second turns that check off.
3. **Ask the person before you:**
   - run anything with `sudo`;
   - install packages (`brew install`, `dnf install`, an installer script);
   - create the Podman VM (`podman machine init`);
   - start a large download, such as `ollama pull` (models are many gigabytes);
   - create or change any file in `~/.config/moatly/` (settings, profiles, agent definitions);
   - enable a profile (in settings or with `-p`): a profile lets the agent inside moatly reach more destinations;
   - change the person's shell startup files (such as `~/.zshrc`) or `PATH` for good.
4. **Do not open or read the person's data folders.** When you start moatly to test it, start it in a new, empty temporary folder.
5. **Do not run a fix that `moatly doctor` marks `needs_human: true`.** Show it to the person and ask them to do it, or to let you do it.

When you ask, say what the command does, what it changes, and roughly how long or how big it is. Then wait for the answer.

## Step 1: Operating system and architecture

Check:

```sh
uname -s   # Darwin (macOS) or Linux
uname -m   # arm64 / aarch64, or x86_64
```

- **macOS on Apple silicon (`Darwin`, `arm64`)** and **Linux on x86_64 with rootless Podman** are supported. Continue.
- **macOS on Intel, and Linux on arm64**: moatly is built for them, but they are not tested. Tell the person this before you go on, and continue only if they agree.
- **Anything else** (Windows, other architectures): moatly does not support it. Stop and tell the person.

Ask the person: only on a platform that is not tested.

## Step 2: Podman (and the Podman VM on macOS)

moatly runs the sandbox in Podman or Docker Desktop (Docker Engine 28 or later). If either one is already installed and running, use it and do not install the other. If neither is installed, recommend Podman (the steps below) and ask the person first. On Linux, Docker is not supported; use Podman there.

Check which one is there:

```sh
command -v podman || ls /opt/podman/bin/podman   # the podman.io installer puts it in /opt/podman/bin
command -v docker || ls ~/.docker/bin/docker /Applications/Docker.app/Contents/Resources/bin/docker
```

If Docker is the one to use, check that its engine is running and is version 28 or later. Older engines have no `isolated` gateway mode, so the agent's network could reach the Docker host:

```sh
docker version --format '{{.Server.Version}}'    # expected: 28.0.0 or later; an error means Docker Desktop is not running
```

If `docker` is not on `PATH`, run it with the full path the first check found.

| Docker problem | Fix | Ask the person? |
|---|---|---|
| The command fails (no server) | Start Docker Desktop | No, but tell the person you started it |
| The version is older than 28 | Update Docker Desktop | Yes (updates an application) |

With `runtime: auto` (the default), moatly tries Podman first, then Docker, so nothing needs to be set when only Docker is installed. If both are installed and the person wants Docker, they set `runtime: docker` in `~/.config/moatly/config.yaml` themselves. Then go to Step 3; the rest of this step is for Podman.

Check Podman:

```sh
podman --version
podman info >/dev/null && echo "podman works"
```

On macOS, Podman runs containers in a Linux VM. Also check it:

```sh
podman machine list                                      # is there a machine, and is it running?
podman machine inspect --format '{{.Rootful}} {{.State}}' # expected: true running
```

If something is missing:

| Missing | Fix | Ask the person? |
|---|---|---|
| Podman on macOS | `brew install podman`, or the installer from [podman.io](https://podman.io/) | Yes (installs a package) |
| Podman on Linux (Fedora) | `sudo dnf install podman` | Yes (`sudo`, installs a package) |
| No Podman VM (macOS) | `podman machine init --rootful` then `podman machine start` | Yes (creates a VM and downloads its disk image) |
| VM exists but is stopped | `podman machine start` | No, but tell the person you started it |

moatly finds Podman in `/opt/podman/bin` even when that folder is not on `PATH`.

## Step 3: The LLM (Ollama and a model)

By default moatly uses a local Ollama at `http://localhost:11434/v1` with the model `qwen3-coder:30b`. If the person already set another LLM in `~/.config/moatly/config.yaml`, step 5 (`moatly doctor`) reports on that one instead; do not change it.

Check:

```sh
command -v ollama
curl -fsS --max-time 3 http://localhost:11434/api/version   # Ollama is running
ollama list                                                 # downloaded models
```

If something is missing:

| Missing | Fix | Ask the person? |
|---|---|---|
| Ollama on macOS | `brew install ollama`, or the app from [ollama.com](https://ollama.com/download) | Yes (installs a package) |
| Ollama on Linux | the official install script from [ollama.com/download/linux](https://ollama.com/download/linux) (uses `sudo`) | Yes (`sudo`, installs software) |
| Ollama not running (macOS, Homebrew) | `brew services start ollama` | Yes (adds a background service) |
| The model | `ollama pull qwen3-coder:30b` (about 18 GB) | Yes (large download). The person may prefer a smaller model; changing `llm.model` in settings is also theirs to decide |

### If the person wants an LLM outside this machine

Do not set it up yourself. Point the person to the README sections ["LLM outside this machine"](../README.md#llm-outside-this-machine) and ["API keys"](../README.md#api-keys). They write `llm.url` and `llm.remote_approved` in `~/.config/moatly/config.yaml`.

### If the LLM needs an API key

Ask the person to run this in their own terminal (not through you):

```sh
moatly login llm
```

It asks for the key with the input hidden and saves it to `<data dir>/llm/key` with mode 0600. Do not run it yourself, and do not pipe a key into it: it refuses input that does not come from a terminal. `moatly config` shows whether a key is saved (`llm.key  set`) without showing the key.

Do not open, print or copy the file afterwards. `moatly doctor` checks it for you (`api_key`).

## Step 4: Install moatly

Check:

```sh
command -v moatly && moatly --help | head -1
```

If it is missing, use the first way that works:

| Way | Command | Ask the person? |
|---|---|---|
| Install script (macOS and Linux) | `curl -fsSL https://raw.githubusercontent.com/tsubasaxZZZ/moatly/main/install.sh \| sh` | Yes (downloads and installs a program) |
| Homebrew (macOS) | `brew install tsubasaxZZZ/tap/moatly` | Yes (installs a package) |
| From source (needs Go and `make`) | `git clone https://github.com/tsubasaxZZZ/moatly && cd moatly && make` → `bin/moatly` | Yes (downloads and builds a program) |

- The install script and Homebrew work only after the first release. If the script fails to download (for example, HTTP 404) or Homebrew cannot find the formula, build from source.
- The install script does not use `sudo`. It checks the download against `checksums.txt` (SHA256) and puts `moatly` in `~/.local/bin`. If that folder is not on `PATH`, it prints the line to add. Adding it to a shell startup file is the person's choice; until then, call `~/.local/bin/moatly` by its full path.
- When built from source, use the full path to `bin/moatly` in the following steps, or ask the person whether to copy it onto their `PATH`.

## Step 5: Check with `moatly doctor`

Run:

```sh
moatly doctor --json
```

`moatly doctor` changes nothing; it only checks. It exits with code 1 if any check fails. The JSON looks like this:

```json
{
  "ok": false,
  "checks": [
    {"id": "config",   "status": "ok",   "detail": "~/.config/moatly/config.yaml (not found; using defaults)", "fix": "", "needs_human": false},
    {"id": "runtime",  "status": "ok",   "detail": "podman 6.2.0 (/opt/podman/bin/podman)", "fix": "", "needs_human": false},
    {"id": "machine",  "status": "ok",   "detail": "podman machine running (rootful)", "fix": "", "needs_human": false},
    {"id": "llm",      "status": "ok",   "detail": "http://localhost:11434 (Ollama)", "fix": "", "needs_human": false},
    {"id": "model",    "status": "fail", "detail": "qwen3-coder:30b is not in Ollama", "fix": "ollama pull qwen3-coder:30b (large download)", "needs_human": true},
    {"id": "api_key",  "status": "skip", "detail": "not needed (local Ollama)", "fix": "", "needs_human": false},
    {"id": "profiles", "status": "skip", "detail": "none enabled", "fix": "", "needs_human": false},
    {"id": "mcp",      "status": "skip", "detail": "none", "fix": "", "needs_human": false},
    {"id": "images",   "status": "skip", "detail": "not built yet (built on the first run; needs the internet)", "fix": "", "needs_human": false}
  ]
}
```

(The `detail` and `fix` texts above are examples; read the real ones.)

For each check:

- `status: "ok"` or `"skip"`: nothing to do.
- `status: "fail"` and `needs_human: false`: you may run the `fix`, then run `moatly doctor --json` again.
- `status: "fail"` and `needs_human: true`: **do not run the `fix`.** Show the person the `id`, the `detail` and the `fix`, and ask them to do it or to let you do it.

Repeat until `"ok": true`. The plain `moatly doctor` (without `--json`) prints the same checks with ✓ (ok), ✗ (fail) and - (skip); show that to the person when it helps.

Ask the person: for every `needs_human: true` fix.

## Step 6: Try moatly in an empty folder

Before you run this, tell the person: **the first run builds the container images**, which downloads a base image and the agent's tools. It can take several minutes. The agent inside moatly does not get the internet; only the build does.

Run moatly once in a new, empty temporary folder, never in the person's data:

```sh
tmp="$(mktemp -d)"
cd "$tmp"
moatly --shell -c 'echo ok'   # expected output: ok
```

`ok` means moatly started the sandbox and ran a command inside it.

moatly keeps a history folder for every work folder, so this run leaves one behind at `<data dir>/sessions/<name of the temporary folder>-<id>/`. Remove the temporary folder, and remove that one session folder only if the person agrees:

```sh
cd - && rmdir "$tmp"
```

If a check fails, moatly does not start: it prints the failed `moatly doctor` check with its fix and `moatly did not start. Run "moatly doctor" for the full check.` (exit code 1). Run `moatly doctor --json` again and read [When something goes wrong](#when-something-goes-wrong).

Ask the person: no, but tell them about the wait before the first run.

## Step 7: Report to the person

Finish with a short report in three parts:

1. **What you installed or started**, with versions (for example: Podman 6.2.0, Podman VM started, moatly from the install script into `~/.local/bin`).
2. **What you asked the person to do**, and whether it is done (for example: `ollama pull qwen3-coder:30b`, the API key file).
3. **What is left**, with the exact command or the `moatly doctor` check that is still failing.

Then tell them how to start: `cd` into the folder they want the agent to look at, and run `moatly` (read-only) or `moatly --rw` (the agent may write there, except `.git`, which stays read-only). Profiles (`-p`) let the agent reach more destinations; enabling one is their decision.

## When something goes wrong

What each `moatly doctor` check means, and the usual fixes. The last column follows the rules at the top of this guide; when the real output says `needs_human: true`, that always wins.

| `id` | What it checks | Usual fixes | Ask the person? |
|---|---|---|---|
| `config` | `~/.config/moatly/config.yaml`, the enabled profiles and the agent definition can be read and are valid. A missing settings file is fine (defaults are used) | Show the error to the person; the settings file is theirs to change | Yes |
| `runtime` | Podman or Docker is found and answers | Start the one that is installed (Podman machine or Docker Desktop); if neither is installed, install Podman (step 2) | Yes |
| `machine` | On macOS, the Podman VM exists and is running. Skipped on Linux | `podman machine start`; if there is no VM, `podman machine init --rootful` | Start: no. Create: yes |
| `llm` | The LLM in `llm.url` answers. A URL outside this machine also needs `llm.remote_approved` | Start Ollama (step 3). For a remote LLM, only the person writes `remote_approved` | Usually yes |
| `model` | The model in `llm.model` is available on the LLM | `ollama pull <model>`, or the person picks another model | Yes (large download) |
| `api_key` | If a key file exists, it is a regular file with mode 0600. Skipped when no key is needed | The person runs `chmod 600` or replaces the file. Never read it | Yes |
| `profiles` | Which profiles are enabled, and how many destinations and tools they add. Skipped when none is enabled. (A missing or invalid profile is reported under `config`.) | Nothing to fix here; enabling a profile is the person's decision | Yes, before enabling one |
| `mcp` | Which outside MCP servers are in use (from the settings file and the enabled profiles) and, for each, whether a token is saved or when the sign-in's access token expires (OAuth). Skipped when none is used. Fails when a token file or the sign-in's state file is not a private regular file, or when the sign-in has expired and cannot be renewed. It never reads a token | A token is saved, and a sign-in is done in the browser, only by the person, in their own terminal (`moatly mcp login <name> --token`, or `moatly mcp login <name>` for OAuth). Adding or removing an MCP server is also their decision | Yes |
| `images` | The container images are built and up to date. Skipped if they are not built yet or out of date (the next run builds them) | Run step 6; the first run builds them | No |

Other things you may see:

- **"run it in a project folder instead"**: moatly will not start in the home folder, `/` or a folder above the home folder. Use an empty temporary folder (step 6).
- **Image build fails while downloading**: the build needs the internet. Check the network and run step 6 again.
- **`ollama` answers on the Mac but not from the sandbox on Linux**: on Linux with rootless Podman, the sandbox may not reach an Ollama that listens only on `127.0.0.1`. This is a known open question for Linux; report it to the person instead of changing Ollama's settings.
- **Something not covered here**: stop, and show the person the command you ran and its output.
