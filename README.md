<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo-light.svg" alt="moatly" width="400">
  </picture>
</p>

# moatly

English | [日本語](README.ja.md)

**moatly runs an AI agent in a container with no route out: the only ways out are the LLM and the destinations you allow.**

You want an AI agent to look into confidential data: logs, support bundles, customer files.
But the data must not leave your machine, and the agent must not damage your machine.

An agent that can read private data, follow instructions hidden in that data (prompt injection), and send data out can be made to leak the data.
moatly removes the third part: the agent's network has no route out and no external DNS, so there is nowhere to send anything except the LLM and the destinations you allow.
The API keys are not in the agent's container either; only the relays outside it hold them.

![A log with a prompt injection, then the container from the inside: the proxy refuses the attacker's URL, a direct connection has no route, there are no keys, the folder is read-only, and the LLM relay refuses /api/pull](demo/demo.gif)

Recorded in CI against real containers (rootless Podman in a Fedora VM, SELinux enforcing); see [demo/](demo/README.md).
A stand-in answers Ollama's version and model endpoints so moatly starts — `--shell` involves no model, and no agent conversation is shown or implied.

## Quick start

You need Podman 6.0 or later (or Docker Desktop on macOS) and an LLM such as Ollama; see [Install](#install) for the details and for Linux.

```sh
curl -fsSL https://raw.githubusercontent.com/tsubasaxZZZ/moatly/main/install.sh | sh
cd ~/cases/1234    # the folder you want the agent to look at
moatly             # goose, this folder read-only, your local LLM, nothing else
```

The first run builds the container images, which needs the internet; the agent itself does not get it.
The default model is `qwen3-coder:30b`, which is a large download; `moatly doctor` tells you what is missing before you start, and `llm.model` in the settings points moatly at a model you already have.

### Try to break out

Do not take the claim above on trust. Open a shell inside and try:

```sh
moatly --shell -c 'curl -sSf --max-time 5 https://example.com'   # no route out, no external DNS
moatly --shell -c 'curl -sSf --max-time 5 https://1.1.1.1'       # direct IP addresses do not work either
moatly --shell -c 'touch /work/x'                                 # the folder is read-only
moatly --shell -c 'curl -s -o /dev/null -w "%{http_code}\n" -X POST http://moatly-llm:11434/api/pull'   # 403: the relay lets through chat only
```

The full list of what is reachable and what is not is in [What the agent can and cannot reach](#what-the-agent-can-and-cannot-reach), and the integration tests check these boundaries against real containers.
If you find a way out that is not listed there, please open an issue.

Setting it up with an AI agent? Give it this repository's URL and point it at [docs/setup-for-agents.md](docs/setup-for-agents.md).
With Claude Code, add the setup skill and ask it to "install moatly":
`/plugin marketplace add tsubasaxZZZ/moatly`, then `/plugin install moatly@moatly`.

moatly runs the agent (goose by default) in a container. The container talks to your local LLM and to nothing else, unless you allow it.
It limits the agent in both directions:

- **Data goes out only through the ways out you allow.** The agent sits on a network with no route out. It reaches only the LLM relay and, if you enable a profile, an allow-listed proxy. Anything the agent can read can reach those, so the data stays with you and them only if you trust the LLM and every destination you allow.
- **The agent touches only the current folder.** It sees the current folder, read-only by default, and no other folder of yours. It runs without root, without capabilities, on a read-only image, and API keys are not put in its container. If you keep the folder read-only, the agent cannot change your files; with `--rw` it can change files that later run on your machine. `.git` stays read-only even with `--rw`. To keep the agent's results without making your data writable, give it a folder just for them with `--out`.

See [What moatly does not protect against](#what-moatly-does-not-protect-against) before you rely on it.

### Why containers

moatly assumes that the agent can be driven by instructions hidden in the data it reads (prompt injection), so it treats the agent as untrusted and puts it in a container.

## How this differs from other sandboxes

There are several good tools in this area, and some isolate more strongly than moatly does.
moatly is narrower: one confidential folder, a local LLM by default, no network at all unless you add a destination, and a relay that checks what the agent asks the LLM to do.
The table is from each project's official documentation, checked in December 2026. "Not documented" means the official docs do not describe it, not that it is impossible.

| | Network by default | API keys inside the sandbox | Checks on the LLM request itself | Files by default | Where it runs |
|---|---|---|---|---|---|
| **moatly** | No route out, no external DNS. Destinations are added one profile at a time | No. Only the relays hold them | Yes: chat and model-list APIs only, the model is replaced with your setting, and requests that would make the LLM fetch from outside (`image_url`, web search, non-function tools) are refused | The current folder only, read-only | This machine, local LLM by default |
| [Docker Sandboxes](https://docs.docker.com/ai/sandboxes/security/) | Deny-by-default policy through a host proxy; the suggested "Balanced" policy allows AI providers, package managers, code hosts and registries | No. The host proxy injects them | Not documented | The workspace you share, read-write; full control inside the VM | Local microVM or Docker's cloud; `sbx` sign-in |
| [Anthropic sandbox-runtime](https://github.com/anthropics/sandbox-runtime) | Denied; a domain allowlist opens it | Configured credentials can be masked; unconfigured files and variables follow the read rules | Generic host and path rules and a library callback; no LLM-specific policy documented | Reads allowed everywhere, writes denied, both configurable | This machine, as an OS process sandbox (bubblewrap on Linux, `sandbox-exec` on macOS), no container |
| [Dev Containers](https://containers.dev/implementors/json_reference/) | Docker's default networking; no built-in egress allowlist documented | Yes, if you pass them in the environment; Git, SSH and GPG credentials are forwarded by default in unsandboxed agent sessions | Not documented | The workspace or repository root, mounted read-write | This machine or a host you connect to |
| Plain Docker or Podman | On, unless you use `--network none` or an internal network; no built-in domain allowlist | Yes, as environment variables or secret files, if the agent needs them | None; you build it | Image plus the mounts you add; writable unless you say otherwise | This machine |
| [E2B](https://docs.e2b.dev/network/internet-access) | Internet on by default; can be turned off or limited by IP, CIDR or domain (domain rules also allow `8.8.8.8` unless you change `dnsServers`) | A placeholder is possible with stored Secrets; plain environment variables are readable inside | Header transforms; no LLM body policy documented | Its own cloud filesystem, not your disk | Cloud microVM, so the data leaves this machine |
| A VM or a second machine | Whatever you configure | Whatever you put there | None, unless you build it | Whatever you copy in | Wherever you put it |

In short: if you want the strongest boundary, a microVM (Docker Sandboxes, E2B) or a separate machine beats a container, and sandbox-runtime is lighter than any container.
Use moatly when the data must stay on this machine, the agent needs no internet, and you also want the one remaining way out — the LLM — to be checked, because an LLM server that can be asked to fetch a URL, pull a model, or answer as a different model is a way out too.
MCP servers get the same treatment here: the token stays in the relay, and only the configured path goes through.

## How it works

```
  current folder ---> /work (read-only; --rw to write)
  --out folder   ---> /out  (writable; only with --out)
                        |
 +----------------------v-------------------------------------------+
 | moatly-internal-<hash>         (no route out, no external DNS)  |
 |                                                                  |
 |   agent (goose)  non-root, no capabilities, read-only image,     |
 |     |      |     no API keys                                     |
 |     |      +-----------------------------+                       |
 |     v                                    v                       |
 |   moatly-llm-<llm>            moatly-proxy-<hash>              |
 |   (front relay)                          |                       |
 +-----|------------------------------------|-----------------------+
       | unix socket in a volume            | moatly-egress
       v                                    v
   moatly-llmup-<llm> (back relay)     only host:443 destinations
   chat and model-list APIs only,       listed in the enabled
   the model fixed; holds the API key   profiles (none by default)
       | moatly-egress (*)
       v
   LLM (Ollama on this machine, or llm.url)
```

(*) With rootless Podman on Linux and an LLM on this machine, the back relay runs on its own network
instead (see [Linux (Fedora)](#linux-fedora)).

`<llm>` stands for the LLM settings (URL and model). Each LLM gets its own relay, so a run
with other LLM settings never changes where the agents of another run send their data.
`<hash>` stands for the set of destinations of the enabled profiles, the relay, the MCP servers and the OpenTelemetry relay. Each set
gets its own internal network and proxy, so agents started with different profiles cannot
reach each other's destinations. Agents with the same destinations and LLM share them.

| Container | Role |
|---|---|
| `moatly-agent-<random>` | The agent. Only on the `moatly-internal-<hash>` of its destinations. One per run. |
| `moatly-llm-<llm>` | Front relay. The agent reaches it as `moatly-llm`. It is only on the internal networks, has no route out and no API key, and passes each connection to the back relay through a unix socket. One per LLM. |
| `moatly-llmup-<llm>` | Back relay to your LLM (a small Go program; the same image as the front relay). Lets through only the chat and model-list APIs, sets `model` to your setting, and refuses requests that would make the LLM server fetch something from outside. The only container that can see the API key. It listens only on the unix socket (in the volume `moatly-llmsock-<llm>`), not on any TCP port, and is not on any internal network. One per LLM. |
| `moatly-proxy-<hash>` | tinyproxy. Lets through only the `host:443` destinations of the enabled profiles. With no profile, it lets nothing through. One per set of destinations. |
| `moatly-svc-<svc>`, `moatly-svcup-<svc>` | Front and back relay to an MCP server you added (see [MCP servers](#mcp-servers)) or to your OpenTelemetry endpoint (see [OpenTelemetry (Langfuse)](#opentelemetry-langfuse)). Same image and same split as the LLM relay; the back relay is the only container that can see the server's token or the endpoint's credentials, and what it lets through is fixed in moatly's code for each kind. One pair per MCP server URL, and one for `otel:` when it is set, only while an agent that uses it runs. |

moatly creates the networks and the relay containers when an agent starts, and removes those that no other running agent uses when it exits. It builds the images (`localhost/moatly-agent`, `localhost/moatly-llm`, `localhost/moatly-proxy`) on first run. Images that are no longer used are removed too (see "Usage").

## What the agent can and cannot reach

| From inside the moatly | Result |
|---|---|
| The current folder at `/work` | ✅ read. Write only with `--rw`; `.git` stays read-only |
| The folder given with `--out`, at `/out` | ✅ read and write. `.git` stays read-only. It must already exist and be outside the current folder |
| The parent folder, or any other folder | ❌ not mounted |
| Your home folder or `/` as the work folder | ❌ moatly refuses to start. Run it in a project folder |
| LLM via `moatly-llm`: `/v1/models`, `/v1/chat/completions` (and for Ollama: `/api/version`, `/api/tags`, `/api/show`, `/api/chat`) | ✅ |
| LLM management APIs (`/api/pull`, `/api/push`, `/api/create`, `/api/delete`), wrong HTTP methods, using the relay as a proxy | ❌ 403 |
| Another model: the `model` that the agent sends | Replaced with `llm.model` |
| Making the LLM server fetch from outside: `image_url` that is not a `data:` URL, `file` and other content parts, `web_search_options`, `plugins`, `models`, `tools` whose type is not `function` | ❌ 400 |
| The internet, with no profile enabled | ❌ |
| Destinations in an enabled profile, HTTPS on port 443 | ✅ |
| An MCP server you added, through `moatly-svc-<svc>`: `POST`, `GET` and `DELETE` on the path of its URL | ✅ |
| Other paths and hosts through the MCP relay, using it as a proxy | ❌ 403 |
| The MCP server's token, its refresh token, or its sign-in (a 401 from the server becomes a 502 that tells you to run `moatly mcp login`) | ❌ |
| Your OpenTelemetry endpoint (`otel:`), through `moatly-svc-<svc>`: `POST` on `/v1/traces` | ✅ |
| Other paths and methods through the OpenTelemetry relay, or its credentials | ❌ |
| Other domains, look-alike domains, plain HTTP, ports other than 443 | ❌ |
| Direct connections by IP address, external DNS lookups | ❌ no route |
| Ollama or other services on the host, directly | ❌ (see [Known limits](#security-model-and-known-limits) for the Podman machine VM on macOS) |
| API keys (environment variables or files) | ❌ |
| Its own conversation history for this folder | ✅ read and write. Other folders' history is not visible |
| Its own configuration file | read-only (moatly writes it on every run) |
| Installing tools at run time (`pip install`, `dnf install`), writing to the image | ❌ |
| root, Linux capabilities, gaining privileges through setuid | ❌ |
| `/tmp` | ✅ writable |

## Install

With the install script (macOS and Linux, arm64 and amd64):

```sh
curl -fsSL https://raw.githubusercontent.com/tsubasaxZZZ/moatly/main/install.sh | sh
```

It downloads the latest release from GitHub Releases, checks it against `checksums.txt` (SHA256) and puts `moatly` in `~/.local/bin`. It does not use `sudo`. If the folder is not on your `PATH`, or Podman or Ollama is missing, it tells you how to add them; it does not install them. Set `MOATLY_VERSION` (such as `v0.1.0`) for another version, and `MOATLY_INSTALL_DIR` for another folder:

```sh
curl -fsSL https://raw.githubusercontent.com/tsubasaxZZZ/moatly/main/install.sh | MOATLY_VERSION=v0.1.0 MOATLY_INSTALL_DIR="$HOME/bin" sh
```

With Homebrew (macOS):

```sh
brew install tsubasaxZZZ/tap/moatly
```

moatly also needs Podman or Docker (to run the sandbox) and an LLM such as Ollama. Go is needed only to build moatly from source.

### macOS (Homebrew)

```sh
brew install go podman ollama

# Podman runs containers in a Linux VM on macOS. Create it once and start it.
podman machine init --rootful
podman machine start

# Start Ollama and download the default model.
brew services start ollama
ollama pull qwen3-coder:30b
```

Podman's own installer (from [podman.io](https://podman.io/)) also works; moatly finds it in `/opt/podman/bin` even when that folder is not on `PATH`. moatly needs Podman 6.0 or later; `moatly doctor` and every start check the version.

Docker Desktop also works instead of Podman (Docker Engine 28 or later). moatly finds `docker` in `~/.docker/bin` or inside `/Applications/Docker.app` even when it is not on `PATH`. With both installed, `runtime: auto` picks Podman; set `runtime: docker` (or `MOATLY_RUNTIME=docker`) to use Docker.

### Linux (Fedora)

> On Linux, moatly supports rootless Podman (6.0 or later). It is tested on Fedora 45 (x86_64) with SELinux left in enforcing mode. moatly is also built for arm64 Linux, but that is not tested.
> Docker on Linux is not supported. Rootful Podman is not tested, so it is not supported either.
>
> Why not Docker on Linux: the agent's network has no route out. The agent reaches only the front relay on that network; the back relay is the one that talks to the LLM. With Docker on Linux, the only way for the back relay to reach an LLM on the host's `127.0.0.1` (Ollama's default) is to give it the host's whole network (`--network host`), which widens the sandbox, so moatly does not do it. Docker Desktop on macOS does not have this problem: its VM forwards to the Mac's `127.0.0.1`.

With rootless Podman and an LLM on this machine, the back relay (`moatly-llmup-<llm>`) runs on its own network (`pasta` with `--map-host-loopback`), so it reaches an Ollama that listens on `127.0.0.1`. The back relay can then reach any service on the host's `127.0.0.1`, not only Ollama. The agent cannot: it reaches only the front relay, which passes the agent's requests through the back relay's checks. This network applies only to the back relay; moatly does not change Podman's settings for your other containers.

On Linux, moatly changes two things about the folders it mounts:

- **SELinux labels.** When SELinux is enabled (Fedora, RHEL), moatly asks Podman to relabel every folder and file it mounts (the work folder, its own session folders and the API key file) with the label shared by containers (the `:z` option). The contents do not change. moatly does not set the old labels back, so other confined programs on the host may lose access to those files. moatly does not relabel your home folder itself, because it refuses to start there. Docker does not get this option.
- **Your user id inside the container (rootless Podman).** With rootless Podman, moatly maps your user to the agent's user in the container (`--userns=keep-id`), so the agent can read the work folder, write to it with `--rw`, and keep its history. Inside the mounted folders, the agent acts as your user; outside them, nothing changes. SELinux, `--cap-drop ALL` and `no-new-privileges` still apply. The relay and proxy containers do not get this option.

```sh
sudo dnf install golang podman

# Ollama's official install script (see https://ollama.com/download/linux)
curl -fsSL https://ollama.com/install.sh | sh
ollama pull qwen3-coder:30b
```

If Fedora's Go is older than the version in `go.mod`, the `go` command downloads the required version by itself (`GOTOOLCHAIN=auto`, the default).

### Build from source

Build from a clone of this repository:

```sh
make              # builds bin/moatly (same as: go build -o bin/moatly ./cmd/moatly)
# or install it into $GOBIN (default: ~/go/bin)
go install ./cmd/moatly
```

The first run builds the container images. That step downloads the base image and the agent's tools, so it needs the internet; the agent itself does not get it.

## Usage

Run moatly in the folder you want the agent to look at:

```sh
cd ~/cases/1234
moatly                         # start the default agent (goose); /work is read-only
moatly --rw                    # let the agent write to this folder (.git stays read-only)
moatly --out ~/cases/1234-notes  # keep /work read-only; let the agent write its results to /out (the folder must exist)
moatly -p docs                 # also use the "docs" profile: its destinations and tools (-p can be repeated)
moatly goose --resume          # pass arguments to the agent (runs: goose session --resume)
moatly --shell                 # open a shell inside the moatly (for checking and debugging)
moatly --shell -c 'ls /work'   # run one command inside the moatly and exit
moatly doctor                  # check that everything moatly needs is in place (changes nothing; --json for scripts)
moatly --version               # print the version of moatly
moatly down                    # remove the proxies and networks that no running agent uses (--dry-run to list only)
moatly down --images           # also remove the moatly images that no running agent uses (rebuilt on the next run)
moatly config                  # show the settings in effect and where each comes from (changes nothing; --json for scripts)
moatly login llm               # save the API key for your LLM (you type it; the input is hidden)
moatly logout llm              # remove the saved API key
moatly mcp add docs <url>      # let the agent use an MCP server through moatly's relay (-p <profile> to add it to a profile)
moatly mcp list                # list the MCP servers, where each is written, and their token or sign-in
moatly mcp login docs          # sign in to an MCP server that uses OAuth, in your browser
moatly mcp login docs --token  # save a fixed token for an MCP server (you type it; the input is hidden)
moatly mcp remove docs         # remove an MCP server and its saved token or sign-in
```

Flags go before the agent name. Everything after the agent name is passed to the agent.
`-c` works only with `--shell`. To open the shell with another agent's settings and history, put the agent name last: `moatly --shell -c 'ls ~/.config' my-agent`.

Before it starts, `moatly` (and `moatly --shell`) runs the `runtime`, `machine`, `llm`, `model` and `api key` checks of `moatly doctor`. If one fails, it prints that check with its fix and does not start (exit code 1):

```
$ moatly
  ✗ model     qwen3-coder:30b is not in Ollama
              fix: ollama pull qwen3-coder:30b  (large download; ask the user first)
moatly did not start. Run "moatly doctor" for the full check.
```

The conversation history is kept per folder in `~/.local/share/moatly/sessions/<folder name>-<id>/`, so running moatly again in the same folder continues where you left off.

When an agent exits, moatly removes what no other running agent uses: its proxy and network, the profile images (`localhost/moatly-agent:<hash>`) not used for 14 days, and old untagged layers of its images. `moatly down` stops agents whose moatly was killed or crashed, and removes the proxies, networks and LLM relay they left behind (the next `moatly` run does the same). `moatly down --images` also removes every moatly image that no running agent uses, including the base images; add `--dry-run` to only list. Images in use by a running agent are listed under "Kept" and stay.

```
$ moatly down --images
Removed:
  container  moatly-proxy-df90a9a5b76a   (no profile)
  network    moatly-internal-df90a9a5b76a
  container  moatly-llm-46737a2d42af
  image      localhost/moatly-agent:fee146235f0945d6   (profiles: docs)
  image      localhost/moatly-agent:latest
  image      localhost/moatly-llm:latest
  image      localhost/moatly-proxy:latest
Images are rebuilt on the next run (needs the internet).
Conversation history and settings are not touched.
```

## Settings

You write the YAML files by hand. `moatly config` shows the values in effect and where each comes from (`default`, the settings file or an environment variable); it changes nothing.

```
$ moatly config
Settings file  ~/.config/moatly/config.yaml   (not found; defaults are used)
Profiles       ~/.config/moatly/profiles/    (available: docs)
Agents         ~/.config/moatly/agents/      (built in: goose)
Data           ~/.local/share/moatly

llm.url                   http://localhost:11434/v1   default
llm.model                 qwen3-coder:30b             MOATLY_LLM_MODEL
llm.context               32768                       default
llm.key                   not set                     ~/.local/share/moatly/llm/key
runtime                   auto (podman)               default
agent                     goose                       default
workdir                   ro                          default
profiles                  (none)                      default
remote_approved           (none)                      default
llm.ca_file               (none)                      default
llm.insecure_skip_verify  false                       default

MCP servers: none (add one with moatly mcp add <name> <url>)

To change a value, edit the settings file. Fields that widen the
sandbox or change whom it trusts (profiles, workdir, remote_approved,
llm.ca_file, llm.insecure_skip_verify) can be set only there.
```

`llm.key` shows only whether the key is saved (and its mode if others can read it), never the key. The MCP servers used in every run are listed with whether a token is saved. `moatly config --json` prints `{"files": {...}, "values": [{"name", "value", "source"}], "mcp": [{"name", "url", "source", "token"}]}`.

### `~/.config/moatly/config.yaml`

Every field is optional. These are the defaults:

```yaml
workdir: ro            # ro | rw. rw is the same as always passing --rw
runtime: auto          # auto | podman | docker (auto tries podman first)
agent: goose           # the agent started by plain `moatly`
profiles: []           # profiles always enabled, e.g. [docs]
llm:
  url: http://localhost:11434/v1   # your LLM, as seen from the host
  model: qwen3-coder:30b
  context: 32768                   # context length in tokens
  remote_approved: ""              # see "LLM outside this machine" below
  ca_file: ""                      # see "Certificates the relay does not trust" below
  insecure_skip_verify: false      # see the same section; a last resort
```

Unknown fields are an error.

### Profiles: `~/.config/moatly/profiles/<name>.yaml`

A profile adds destinations the agent may reach through its proxy, and tools for the agent:

```yaml
# ~/.config/moatly/profiles/docs.yaml
egress:
  - docs.python.org:443
```

| Field | What it adds |
|---|---|
| `egress` | Destinations, each `host:443` with a domain name. Wildcards, IP addresses and other ports are refused |
| `packages` | Fedora packages, installed with `dnf` |
| `tools` | Binaries pinned by URL and SHA256, one per architecture |
| `containerfile` | Your own Containerfile, for anything else |
| `state` | Folders under `/home/agent` that the tools write to, kept per work folder |

Unknown fields are an error, also inside `tools`.
Enable a profile with `-p docs`, or always with `profiles: [docs]` in `config.yaml`.
Profiles are read only from your own settings folder. Nothing inside the work folder can enable them.

#### Adding tools

The agent image (`localhost/moatly-agent`) has goose and general tools: python3, jq, ripgrep, git, less, findutils, tar, bzip2, gzip, file, procps and curl.
When the enabled profiles have `packages`, `tools` or `containerfile`, moatly builds one more image on top of it, tagged `localhost/moatly-agent:<hash>`, and reuses it while the profiles and the base image stay the same.
**Downloads happen only while moatly builds that image, outside the sandbox.** The running agent still cannot reach the internet.

```yaml
# ~/.config/moatly/profiles/mytools.yaml
packages: [nmap, bind-utils]
tools:
  - name: omc                  # installed as /usr/local/bin/omc
    bin: omc                   # path of the binary inside the archive
    amd64: { url: https://github.com/gmeghnag/omc/releases/download/v3.20.0/omc_Linux_x86_64.tar.gz, sha256: c1993f1f198538e5e7a46b894f6b6b5a5b960c5eca8dfe938c1b892d3f87eef1 }
    arm64: { url: https://github.com/gmeghnag/omc/releases/download/v3.20.0/omc_Linux_arm64.tar.gz, sha256: 9d6e320e1aa89a56749c183e94a2e2e20b9d156fd5694cefa7e8bed83abd517c }
  - name: yq                   # a single binary: no bin
    arm64: { url: https://github.com/mikefarah/yq/releases/download/v4.54.3/yq_linux_arm64, sha256: 89f69310b61b68d1245065a1241d1fc843f7a36cd6103ffd77ad987613bd1b67 }
containerfile: mytools/Containerfile   # relative to the profiles folder, or an absolute path
state: [.omc]                          # omc writes ~/.omc; keep it per work folder
```

Rules, checked when moatly reads the profile:

- `packages`: package names only (letters, digits and `._+-`, not starting with `-`).
- `tools`: `name` uses `a-z`, `0-9` and `._-`. `url` must be `https://`. `sha256` must be 64 hexadecimal digits. Write `amd64`, `arm64` or both; the build stops with the tool's name if the architecture it builds for is missing.
- A URL ending in `.tar.gz`, `.tgz`, `.tar.bz2` or `.tar.xz` is an archive and needs `bin`, a relative path without `..`. Any other URL is a single binary and must not have `bin`.
- If two enabled profiles have a tool with the same name but different downloads, moatly stops.
- `state`: paths relative to `/home/agent`, without `.`, `..` or unusual characters. The image is read-only, so a tool that writes to its own folder (omc writes `~/.omc`) needs it listed here. moatly mounts each path writable from `<data dir>/sessions/<folder>/profile-state/<path>`, only while the profile is enabled, and the content stays for the next run in the same work folder. A path that overlaps the agent's configuration folder (`.config/goose` for goose) or the agent definition's own `state` folders is refused.
- The layers are added in this order: the `packages` of all profiles in one `dnf` step, then `tools`, then each profile's `containerfile` in profile order.

A `containerfile` must start with these two lines. moatly passes the image to build on as `--build-arg BASE=<image>`, and uses the Containerfile's folder as the build context:

```dockerfile
ARG BASE
FROM ${BASE}
USER root
RUN dnf install -y --setopt=install_weak_deps=False strace && dnf clean all
```

The base image runs as the user `agent` (uid 1000). moatly always starts the agent with `--user 1000:1000`, so a `USER root` in your Containerfile affects only the build.
The hash covers the contents of the Containerfile, not other files it copies; change the Containerfile to rebuild after changing them.

#### Example: reading public documentation

[`examples/profiles/docs.yaml`](examples/profiles/docs.yaml) allows `docs.python.org:443` and `pkg.go.dev:443` and adds yq (reads and edits YAML, JSON and TOML). yq writes to no folder of its own, so the file shows how to write `state` only in a comment. Copy it to use it:

```sh
mkdir -p ~/.config/moatly/profiles
cp examples/profiles/docs.yaml ~/.config/moatly/profiles/
moatly -p docs
```

### Environment variables

| Variable | Overrides |
|---|---|
| `MOATLY_LLM_URL` | `llm.url` |
| `MOATLY_LLM_MODEL` | `llm.model` |
| `MOATLY_LLM_CONTEXT` | `llm.context` |
| `MOATLY_RUNTIME` | `runtime` |
| `MOATLY_AGENT` | `agent` |
| `MOATLY_CONFIG` | the location of `config.yaml` (absolute path). `profiles/` and `agents/` are read from the same folder |
| `XDG_CONFIG_HOME` | `~/.config` (if it is an absolute path) |
| `XDG_DATA_HOME` | `~/.local/share` (if it is an absolute path) |

**Fields that widen the sandbox or change whom it trusts (`profiles`, `workdir`, `llm.remote_approved`, `llm.ca_file`, `llm.insecure_skip_verify`) can be changed only in the settings file**, not with environment variables.

### LLM outside this machine

If `llm.url` is not `localhost`, `127.0.0.1` or `::1`, your data is sent to that server.
moatly refuses to start unless `llm.remote_approved` in `config.yaml` is exactly the same URL as `llm.url`. A person has to write it there.

moatly asks the URL for `/api/version` for 3 seconds. If it answers with a version, moatly treats it as Ollama; if it answers otherwise, as an OpenAI-compatible API. If it cannot reach the URL, moatly does not start.

#### Certificates the relay does not trust

The LLM relay checks the certificate of an `https` LLM against the CA list in its own image, not your Mac's keychain. A server whose certificate comes from a company's own CA, or a self-signed one, fails with `502 Bad Gateway` in the agent and `x509: certificate signed by unknown authority` in the relay's log (`podman logs moatly-llmup-<hash>`), even when `moatly doctor` passes.

There are two ways to use such a server. Use the first one whenever you can.

**1. Add the CA: `llm.ca_file`.** If the certificate comes from a CA that you have as a file (a company CA, for example), tell moatly to trust that CA too. The certificate check stays on.

```yaml
llm:
  url: https://llm.internal.example.com/v1
  remote_approved: https://llm.internal.example.com/v1
  ca_file: corp-ca.pem   # only for https; only in this file
```

- The file holds one or more CA certificates in PEM form (`-----BEGIN CERTIFICATE-----`). moatly trusts them in addition to the usual CA list, for the LLM only.
- Write an absolute path, or a path relative to the folder of `config.yaml` (above: `~/.config/moatly/corp-ca.pem`). `~` is not expanded. The file must be a regular file, not a symbolic link. Keep it outside the folders where you run agents, so that an agent cannot replace it.
- The relay, the check at start and `moatly doctor` all use the same CA. `moatly doctor` shows it on the `llm` line, and `moatly config` shows the path.
- moatly reads the file at each start and hands a copy to the relay only; the agent's container does not get it. After you change the file, the next start uses the new content.
- If the file is missing or has no certificate, moatly does not start and `moatly doctor` reports it.
- Which CA to trust decides who can receive your data, so a person writes this line. An AI agent must not write it.

**2. Last resort: turn the check off with `llm.insecure_skip_verify`.** Use it only when you cannot get a CA file, for example for a self-signed server.

```yaml
llm:
  url: https://llm.internal.example.com/v1
  remote_approved: https://llm.internal.example.com/v1
  insecure_skip_verify: true   # only for https; only in this file
```

- **What you lose:** moatly no longer checks that the server is the one you approved. Whoever can get onto the path to that server (with a spoofed DNS answer, or a machine in the middle) receives what the agent sends and your API key.
- moatly prints a warning on every start, `moatly doctor` shows it on the `llm` line, and the relay logs it. An AI agent must not write this line.
- You cannot write it together with `ca_file`; moatly refuses a settings file that has both.

Both settings apply to the LLM only, not to MCP servers.

#### Example: the Claude API (Anthropic)

The Claude API has an [OpenAI-compatible endpoint](https://platform.claude.com/docs/en/cli-sdks-libraries/libraries/openai-sdk), so moatly can use it as an OpenAI-compatible API:

```yaml
# ~/.config/moatly/config.yaml
llm:
  url: https://api.anthropic.com/v1
  model: claude-opus-5-5                         # or another Claude model
  context: 200000                                # context length in tokens; see below
  remote_approved: https://api.anthropic.com/v1  # the same as url
```

Then save a Claude API key (created in the Claude Console) with `moatly login llm`, and check with `moatly doctor`.

- The files the agent reads are sent to Anthropic.
- goose starts summarizing older messages at 80% of `context` or at 225,000 tokens, whichever comes first. With the default of 32768, it would start summarizing much earlier than Claude needs.
- You need an API key from the Claude Console. Signing in to Claude Code with a Claude subscription does not give you a key that moatly can use.
- Anthropic describes this endpoint as mainly meant for testing and comparing models, not as a long-term solution for most production uses.

## API keys

If your LLM needs an API key, save it with `moatly login llm` and type the key in your terminal:

```
$ moatly login llm
API key for the LLM at https://llm.example.com/v1
(input is hidden; press Enter when done):
Saved to ~/.local/share/moatly/llm/key (mode 0600).
Only the LLM relay reads it. The agent never sees the key.
```

- A person runs it in a terminal. If the input does not come from a terminal (`echo sk-... | moatly login llm`, a script or an AI agent), it refuses and exits with code 1, so the key does not pass through scripts or agents.
- The key is saved to `<data>/llm/key` (`<data>` is `~/.local/share/moatly`, or `$XDG_DATA_HOME/moatly`) with mode 0600, in the folder `<data>/llm` with mode 0700. That folder holds only the LLM key. Spaces and line breaks around the key are removed; an empty key is not saved. If a key is already saved, it asks `Replace it? [y/N]`. If the file or its folder is a symbolic link, it stops without writing.
- `moatly login` handles only the API key. The LLM URL, model and `llm.remote_approved` stay in the settings file.
- `moatly logout llm` removes the file.
- You can also write the file yourself (for example with your editor, then `chmod 600`). The file must be a regular file (not a symbolic link) that no group or other user can read. If it is, moatly stops and tells you to run `chmod 600`.
- Only the back relay (`moatly-llmup-<llm>`) mounts the folder `<data>/llm`, read-only. The relay drops any `Authorization` header that the agent sends and adds `Bearer <key>` itself.
- The relay reads the key on every request, so after you replace the key, requests use the new key, also from agents that are already running. Nothing is restarted. With the Podman machine on macOS, the VM can take about 5 seconds to see the replaced file; requests sent during that time go without a key.
- If `<data>/llm` is a symbolic link, moatly stops (it would mount the link's target).
- The agent's container gets neither the key nor any file or variable that contains it.

## MCP servers

The agent can use MCP servers outside the sandbox that speak Streamable HTTP. Add one in your terminal:

```
$ moatly mcp add docs https://mcp.example.com/mcp
Added the MCP server docs (https://mcp.example.com/mcp) to ~/.config/moatly/config.yaml.
The agent reaches it through moatly's relay, in every run. What the agent sends to it leaves this machine.
If it needs a token, save it with: moatly mcp login docs --token
```

- A person runs `moatly mcp add` in a terminal; that is the approval to send data to the server. If the input does not come from a terminal, it refuses.
- By default the server goes into `mcp:` in the settings file and is used in every run. With `-p <profile>`, it goes into `mcp:` in that profile (the file is created if needed) and is used only when the profile is enabled. You can also write it yourself:

  ```yaml
  # ~/.config/moatly/config.yaml, or a profile
  mcp:
    docs:
      url: https://mcp.example.com/mcp
  ```

- A name uses `a-z`, `0-9` and `-` (`developer` is taken by goose). If the same name is in two places that are both in effect, moatly does not start and says where. A URL outside this machine must use `https`; a user name, query or `#` is not allowed.
- The agent never talks to the server directly. moatly adds the server to goose's settings as `http://moatly-svc-<svc>:11434<path>`. The front relay there passes the connection to the back relay `moatly-svcup-<svc>`, which sends to the server only `POST`, `GET` and `DELETE` on the path of the URL, and only the headers MCP needs. Server-sent events are passed on as they arrive. The server is not added to any profile's `egress`.
- If the server needs a fixed token (an API key or a personal access token), save it:

  ```
  $ moatly mcp login docs --token
  Token for the MCP server docs at https://mcp.example.com/mcp
  (input is hidden; press Enter when done):
  Saved to ~/.local/share/moatly/mcp/5c1f0b6a2d3e/token (mode 0600).
  Only the relay for docs reads it. The agent never sees the token.
  ```

  It works like `moatly login llm`: only in a terminal, hidden input, mode 0600 in a folder with mode 0700, no symbolic links. The token is saved per URL in `<data>/mcp/<hash>/token`, so if the URL in the settings changes, the old token is not used. Only that server's back relay mounts `<data>/mcp/<hash>/`, read-only. It reads the token on every request, drops any `Authorization` header from the agent and adds `Bearer <token>` itself.
- If the server uses OAuth, sign in in your browser. `moatly mcp add` does this right away when the server asks for it (it answers 401 with a `resource_metadata`); later, run `moatly mcp login <name>` without `--token`:

  ```
  $ moatly mcp login docs
  Sign in to https://mcp.example.com/mcp in your browser. If it does not open, open this URL:
    https://auth.example.com/authorize?...
  Waiting for the sign-in (up to 5m0s)...
  Signed in to the MCP server docs (https://mcp.example.com/mcp).
  moatly renews the access token while it runs. Only the relay for docs reads the access token; the refresh token stays on this machine, outside every container.
  ```

  moatly follows the MCP specification: it finds the authorization server through the server's metadata, identifies itself with its Client ID Metadata Document (`https://tsubasaxzzz.github.io/moatly/oauth/client-metadata.json`) when the server supports it, or else registers itself (Dynamic Client Registration), and signs in with PKCE (`S256`), receiving the answer on `127.0.0.1`. Only in a terminal. The refresh token is saved in `<data>/mcp-oauth/<hash>/`, which no container sees; only the access token goes into `<data>/mcp/<hash>/token` for the relay. While moatly runs (and when it starts), it renews the access token once half of its lifetime has passed. If several moatly run at once, one renews and the others use the new token. If renewal fails, moatly prints a warning that asks you to run `moatly mcp login <name>` again. If the server refuses registration and accepts Client ID Metadata Documents only from some domains, ask its administrator to allow `tsubasaxzzz.github.io`.
- If the server answers 401 (it needs a sign-in or a token), the relay does not pass it to the agent. The agent gets a 502 that says to run `moatly mcp login <name>`, without the server's `WWW-Authenticate` header, so it never tries to sign in from inside the sandbox.
- MCP servers that run inside the sandbox (stdio) are not supported.
- `moatly mcp list` shows every server written in the settings file and in profiles, where it is written, and whether a token is saved or when the sign-in's access token expires (never a token). `moatly config` and `moatly doctor` show the servers used in every run.
- `moatly mcp remove <name>` removes the server and its saved token or sign-in (they stay if another name uses the same URL). Add `-p <profile>` when the name is in more than one place. `moatly mcp login <name> --token` replaces a sign-in with a fixed token, and a sign-in replaces a fixed token.

## OpenTelemetry (Langfuse)

The agent's OpenTelemetry can go to an OTLP/HTTP endpoint on your machine or outside it, such as a self-hosted [Langfuse](https://langfuse.com) or an OpenTelemetry collector. You then see each of goose's LLM calls (model, tokens, time) and tool calls as spans. The agent sends to moatly's relay, and the relay adds your credentials.

To send to Langfuse on this machine:

1. Start Langfuse with its own guide: [Self-host Langfuse](https://langfuse.com/self-hosting) (for one machine, [Docker Compose](https://langfuse.com/self-hosting/deployment/docker-compose)). moatly does not install or start it. Create a project and its API keys (a public key `pk-lf-...` and a secret key `sk-lf-...`).
2. Add `otel:` to the settings file:

   ```yaml
   # ~/.config/moatly/config.yaml
   otel:
     endpoint: http://localhost:3000/api/public/otel   # the OTLP/HTTP base; goose adds /v1/traces
     capture_content: false                            # optional; see below
   ```

3. Save the keys in your terminal:

   ```
   $ moatly login otel
   Public key (user name) for the OpenTelemetry endpoint at http://localhost:3000/api/public/otel: pk-lf-...
   Secret key (password)
   (input is hidden; press Enter when done):
   Saved to ~/.local/share/moatly/otel/auth (mode 0600).
   Only the OpenTelemetry relay reads it. The agent never sees it.
   ```

4. Run `moatly` as usual. The traces appear in Langfuse (see Langfuse's [OpenTelemetry](https://langfuse.com/integrations/native/opentelemetry) page for what it accepts).

Details:

- `otel:` can be set only in the settings file, not in a profile, a flag or an environment variable. Writing it there is your approval to send traces to that endpoint. Without `endpoint`, moatly starts nothing for it and passes nothing to the agent.
- The endpoint follows the rules of an MCP server's URL: outside this machine it must use `https`; a user name, query or `#` is not allowed. Credentials are never written there; save them with `moatly login otel`. moatly sends traces only (no metrics or logs), and cannot add other headers: the `headers` and `signals` of v0.4.0 are removed, and a settings file that still has them is refused.
- `moatly login otel` saves Basic authentication (`Basic base64(<public key>:<secret key>)`, what Langfuse uses). For an endpoint that takes a bearer token, run `moatly login otel --bearer`. An endpoint that needs no credentials (a local collector) works without login. Both work only in a terminal, like `moatly login llm`. `moatly logout otel` removes the saved value.
- The agent gets `OTEL_EXPORTER_OTLP_ENDPOINT=http://moatly-svc-<svc>:11434`, `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`, `OTEL_TRACES_EXPORTER=otlp`, and `none` for `OTEL_METRICS_EXPORTER` and `OTEL_LOGS_EXPORTER`. The back relay `moatly-svcup-<svc>` sends only `POST` on `/v1/traces` to `<endpoint>/v1/traces`, drops the agent's `Authorization` and other headers, adds your saved credentials, and refuses bodies over 16 MiB. Only OTLP over HTTP; gRPC is not supported.
- **Traces carry data out of the sandbox.** `capture_content: true` sets `OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT=true`, so the spans include the messages to and from the LLM and the tool arguments and results. Even with `false`, goose puts the user's prompt (`user_message`, `trace_input`), the answer (`trace_output`) and tool arguments (`input`) into some older fields. Send traces only to an endpoint you trust with what the agent reads.
- `moatly config` shows the endpoint, `capture_content` and whether credentials are saved (never the credentials). `moatly doctor` checks them too.

## Adding an agent

An agent is a YAML file. goose is built in. Put your own definitions in `~/.config/moatly/agents/<name>.yaml`; a file with the same name as a built-in one replaces it.

```yaml
# ~/.config/moatly/agents/my-agent.yaml
name: my-agent
command: [my-agent, chat]        # `moatly my-agent --foo` runs: my-agent chat --foo
config:                          # optional: a config file that moatly writes on every run (read-only for the agent)
  path: /home/agent/.config/my-agent/config.yaml
  template: my-agent-config.yaml.tmpl   # in the same folder as this file
env:                             # environment variables; no secrets here
  MY_AGENT_MODEL: '{{ .Model }}'
state:                           # folders the agent may write to; kept per work folder
  - /home/agent/.local/share/my-agent
```

```yaml
# ~/.config/moatly/agents/my-agent-config.yaml.tmpl
base_url: {{ .BaseURL }}
model: {{ .Model }}
context: {{ .Context }}
```

Templates (Go `text/template`) can use `.Mode` (`ollama` or `openai`), `.BaseURL` (`http://moatly-llm:11434`), `.Model` and `.Context`.
The built-in [goose definition](internal/agent/builtin/goose.yaml) is a complete example.

**A definition cannot widen the sandbox.** It has no fields for networks, permissions or mounts; unknown fields (at any depth) are an error, and `config.path` and `state` must be under `/home/agent/`.
The command runs in the moatly agent image, so the program must be in that image ([`containers/agent/Containerfile`](containers/agent/Containerfile)), or added by a profile (see "Adding tools").

## What moatly does not protect against

- **What the agent sends to the LLM and to the destinations you allow.** Anything the agent can read can reach them, and moatly does not inspect it. What happens to it there is up to them. This includes a remote LLM you approved with `remote_approved`.
- **Other sites behind an allowed destination.** The proxy checks only the name the agent asks for (`host:443`) and does not look inside the encrypted connection. Other sites served from the same addresses, such as sites behind the same CDN, can be reached through a connection to an allowed name.
- **Files changed with `--rw`.** With `--rw`, moatly mounts the `.git` at the top of the work folder read-only on top of `/work` (a folder, or the `.git` file of a git worktree), because changes to `.git/hooks` and `.git/config` do not show in `git diff` and run as soon as you type `git status` or `git commit` on your machine. The agent therefore cannot commit; do that yourself after review. If `.git` is a symbolic link, moatly does not start with `--rw`.
  The agent can still change everything else in the work folder: source code, build scripts, `Makefile`, `.envrc`, the scripts in `package.json`, `.vscode/tasks.json` and so on. These show in `git diff`, but they run on your machine, outside the sandbox, when you later build, test or open the folder there. moatly also does not protect a `.git` further down in the work folder (a nested repository) or a `.git` the agent creates; the `git status` of your repository shows them as untracked folders.
  To keep results, use `--out` with a folder just for them instead of `--rw`: the data stays read-only. Otherwise `--rw` is safest in a copy of a folder. If you use it in a git repository, review `git diff` and `git status` as you would review someone else's code, before you use the result.
- **Files written to the `--out` folder.** The agent can write anything there, including scripts and documents with links. They run on your machine only if you run or open them, so treat them as you would files from someone else. The agent can also read and change what is already in the folder, so give it a folder just for the results.
- **Copies in the conversation history.** The session folder (`~/.local/share/moatly/sessions/<folder name>-<id>/`) keeps copies of what the agent read. moatly does not remove it, not even with `moatly down`. Delete it yourself when you no longer need it.
- **Profiles at build time.** `tools`, `packages` and `containerfile` run when moatly builds the agent image, outside the sandbox and with network access. Enable only profiles you trust as much as a program you install.
- **Holes in the container runtime, the kernel or the VM.** A vulnerability in Podman, Docker, the Linux kernel or the VM they run in can break the sandbox. On macOS with a rootful Podman machine, the agent can also reach services inside the VM (see [Known limits](#security-model-and-known-limits)).
- **Your own environment.** Environment variables such as `MOATLY_CONFIG`, `XDG_CONFIG_HOME` and `XDG_DATA_HOME` change where moatly reads its settings (including `profiles` and `remote_approved`) and keeps its data. moatly trusts the shell and the environment you run it from.

## Security model and known limits

moatly itself decides the sandbox: networks, permissions and mounts. Agent definitions, profiles and anything inside the work folder cannot widen it. Only your settings folder and `-p` can add destinations.

| Topic | Status |
|---|---|
| Podman on macOS | Supported. Needs Podman 6.0 or later: `moatly doctor` and every start stop on an older one |
| Podman machine VM is reachable (macOS, rootful) | **Known limit.** On a rootful Podman machine, the gateway of each `moatly-internal-<hash>` is on the VM, so the agent can reach services that listen on `0.0.0.0` inside the VM, such as the VM's sshd (its login key stays on the Mac) |
| Docker Desktop on macOS | Supported. Needs Docker Engine 28 or later (`moatly doctor` and every start stop on an older engine). moatly creates each `moatly-internal-<hash>` with the gateway mode `isolated`, so, unlike the Podman machine above, the agent cannot reach services in the Docker Desktop VM |
| Podman on Linux | Supported with rootless Podman 6.0 or later. moatly relabels the mounted folders for SELinux and maps your user to the agent's user (see [Linux (Fedora)](#linux-fedora)). Rootful Podman is not tested, so it is not supported |
| Docker on Linux | Not supported. The relay could reach an LLM on the host's `127.0.0.1` only with the host's whole network (`--network host`), which widens the sandbox (see [Linux (Fedora)](#linux-fedora)). moatly does not stop you from using it, but then the relay cannot reach an LLM that listens only on `127.0.0.1`, and with SELinux enabled the agent may not be able to read the work folder, because Docker mounts are not relabeled |
| Apple container | Not supported. The sandbox can be built, but its rules live inside the same kernel as the agent and there is no seccomp, so it is weaker than Podman or Docker. See [docs/design.md](docs/design.md#runtimes) |
| Data sent to an allowed destination | Not inspected. Once you allow a destination with a profile, or a remote LLM with `remote_approved`, the agent can send it anything it can read |
| Agent image | Builds on amd64 (x86_64) and arm64 (such as Apple silicon Macs). It picks the goose binary, and the `tools` of the profiles, for the architecture it builds for, and stops on any other architecture. An amd64 image run under emulation (`--platform linux/amd64` on an Apple silicon Mac) can be built, but some tools crash in it, such as omc |
| Tools from profiles | Downloaded while building, outside the sandbox, and checked against the SHA256 you wrote. `packages` and `containerfile` are not pinned the same way: they get whatever the Fedora mirrors or your Containerfile give at build time. A `containerfile` runs any command you write during the build, with network access |
| Left over after a crash | If moatly is killed (`kill -9`) or crashes, its agent container can keep running with nobody attached, and its proxy and network stay. The next `moatly` run, or `moatly down`, stops such an agent (shown as "orphaned: its moatly is gone") and removes what no running agent uses. It only stops agents started with the same data folder (`XDG_DATA_HOME`); agents from another data folder, and agents started by an earlier version of moatly, are not stopped |
| Disk used by images | Each set of profile tools has its own image (`localhost/moatly-agent:<hash>`). moatly removes one when it has not been used for 14 days (it records the last use in `<data folder>/images.json`). Run `moatly down --images` to remove all moatly images now |

## Development

This project uses test-driven development: write a failing test first, make it pass with the smallest change, then refactor. See [AGENTS.md](AGENTS.md) for the rules and [docs/design.md](docs/design.md) for the design decisions and the reasons behind them.

```sh
make          # build bin/moatly
make check    # go vet, the unit tests (go test ./...) and the install.sh test (tests/install.sh)
make help     # list all targets
```

`make check` needs no container runtime; CI runs it on Ubuntu and macOS for every pull request. CI also runs the integration tests below with Podman in a Fedora 45 VM on Linux. It cannot run them on macOS, so run them on your Mac when you change the sandbox. See [CONTRIBUTING.md](CONTRIBUTING.md) for how to send a change.

The integration tests run the real sandbox with Podman, or with Docker when `MOATLY_RUNTIME=docker` is set. They use a temporary settings file (`MOATLY_CONFIG`) and data folder (`XDG_DATA_HOME`), so your own settings are not touched. The tests are in `tests/integration/`: Go tests, and [testscript](https://pkg.go.dev/github.com/rogpeppe/go-internal/testscript) files in `tests/integration/testdata/`. They build moatly themselves. The network and work folder tests expect Ollama on `127.0.0.1:11434` with the default model (`qwen3-coder:30b`); to use another model you already have, set `MOATLY_TEST_LLM_MODEL` (such as `MOATLY_TEST_LLM_MODEL=deepseek-r1:8b make test-workdir`). The tests check that the model is listed but never run it (no chat requests reach it), so a small model is enough. On a machine without Ollama, see the stand-in in `tests/fake-ollama.conf`. The tests ignore `MOATLY_LLM_URL` and `MOATLY_LLM_MODEL` from your shell.

```sh
make integration   # all of the ones below
make integration-docker  # the same with Docker (MOATLY_RUNTIME=docker)
make test-net      # net_test.go: what the agent can and cannot reach
make test-agent    # testdata/agent.txtar: the agent's container: tools, permissions, read-only image
make test-workdir  # testdata/workdir.txtar: work folder, conversation history, agent config, API key
make test-mcp      # testdata/mcp.txtar: outside MCP servers through the relay
make test-oauth    # testdata/oauth.txtar: MCP OAuth sign-in and token renewal
make test-tls      # testdata/tls.txtar: an LLM with a private CA or a self-signed certificate
make test-otel     # testdata/otel.txtar: OpenTelemetry through the relay
```

They run with `go test -v`: each check is a subtest, a `# item:` line or a `batch add` line, and `go test` fails if any check fails. A known risk that is accepted is logged as `KNOWN`.

## License

[Apache License 2.0](LICENSE)
