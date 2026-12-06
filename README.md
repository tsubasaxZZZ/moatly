<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo-light.svg" alt="moatly" width="400">
  </picture>
</p>

# moatly

English | [日本語](README.ja.md)

**moatly runs an AI agent in a container with no route out: the only ways out are the LLM and the destinations you allow.**

Setting it up with an AI agent? Give it this repository's URL and point it at [docs/setup-for-agents.md](docs/setup-for-agents.md).
With Claude Code, add the setup skill and ask it to "install moatly" (works once the repository is public and the first release is out):
`/plugin marketplace add tsubasaxZZZ/moatly`, then `/plugin install moatly@moatly`.

You want an AI agent to look into confidential data: logs, support bundles, customer files.
But the data must not leave your machine, and the agent must not damage your machine.

moatly runs the agent (goose by default) in a container. The container talks to your local LLM and to nothing else, unless you allow it.
It limits the agent in both directions:

- **Data goes out only through the ways out you allow.** The agent sits on a network with no route out. It reaches only the LLM relay and, if you enable a profile, an allow-listed proxy. Anything the agent can read can reach those, so the data stays with you and them only if you trust the LLM and every destination you allow.
- **The agent touches only the current folder.** It sees the current folder, read-only by default, and no other folder of yours. It runs without root, without capabilities, on a read-only image, and API keys are not put in its container. If you keep the folder read-only, the agent cannot change your files; with `--rw` it can change files that later run on your machine.

See [What moatly does not protect against](#what-moatly-does-not-protect-against) before you rely on it.

### Why containers

moatly assumes that the agent can be driven by instructions hidden in the data it reads (prompt injection), so it treats the agent as untrusted and puts it in a container.

## How it works

```
  current folder ---> /work (read-only; --rw to write)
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
`<hash>` stands for the set of destinations of the enabled profiles and the relay. Each set
gets its own internal network and proxy, so agents started with different profiles cannot
reach each other's destinations. Agents with the same destinations and LLM share them.

| Container | Role |
|---|---|
| `moatly-agent-<random>` | The agent. Only on the `moatly-internal-<hash>` of its destinations. One per run. |
| `moatly-llm-<llm>` | Front relay. The agent reaches it as `moatly-llm`. It is only on the internal networks, has no route out and no API key, and passes each connection to the back relay through a unix socket. One per LLM. |
| `moatly-llmup-<llm>` | Back relay to your LLM (a small Go program; the same image as the front relay). Lets through only the chat and model-list APIs, sets `model` to your setting, and refuses requests that would make the LLM server fetch something from outside. The only container that can see the API key. It listens only on the unix socket (in the volume `moatly-llmsock-<llm>`), not on any TCP port, and is not on any internal network. One per LLM. |
| `moatly-proxy-<hash>` | tinyproxy. Lets through only the `host:443` destinations of the enabled profiles. With no profile, it lets nothing through. One per set of destinations. |

moatly creates the networks and the relay containers when an agent starts, and removes those that no other running agent uses when it exits. It builds the images (`localhost/moatly-agent`, `localhost/moatly-llm`, `localhost/moatly-proxy`) on first run. Images that are no longer used are removed too (see "Usage").

## What the agent can and cannot reach

| From inside the moatly | Result |
|---|---|
| The current folder at `/work` | ✅ read. Write only with `--rw` |
| The parent folder, or any other folder | ❌ not mounted |
| Your home folder or `/` as the work folder | ❌ moatly refuses to start. Run it in a project folder |
| LLM via `moatly-llm`: `/v1/models`, `/v1/chat/completions` (and for Ollama: `/api/version`, `/api/tags`, `/api/show`, `/api/chat`) | ✅ |
| LLM management APIs (`/api/pull`, `/api/push`, `/api/create`, `/api/delete`), wrong HTTP methods, using the relay as a proxy | ❌ 403 |
| Another model: the `model` that the agent sends | Replaced with `llm.model` |
| Making the LLM server fetch from outside: `image_url` that is not a `data:` URL, `file` and other content parts, `web_search_options`, `plugins`, `models`, `tools` whose type is not `function` | ❌ 400 |
| The internet, with no profile enabled | ❌ |
| Destinations in an enabled profile, HTTPS on port 443 | ✅ |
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

> These two ways work after the first release; until then, [build from source](#build-from-source).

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

> **Not supported yet.** moatly is built for Linux and is expected to work, but only macOS is supported for now.
> Use rootless Podman on Linux. Docker on Linux is not supported, and with rootful Podman the LLM relay cannot reach an Ollama that listens only on `127.0.0.1` (Ollama's default).
>
> Why not Docker on Linux: the agent's network has no route out, so the LLM relay has to sit on that network and reach the LLM from there. With Docker on Linux, the only way for the relay to reach an LLM on the host's `127.0.0.1` is to give the back relay the host's whole network (`--network host`), which widens the sandbox, so moatly does not do it. Docker Desktop on macOS does not have this problem: its VM forwards to the Mac's `127.0.0.1`.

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
moatly --rw                    # let the agent write to this folder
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

llm.url          http://localhost:11434/v1   default
llm.model        qwen3-coder:30b             MOATLY_LLM_MODEL
llm.context      32768                       default
llm.key          not set                     ~/.local/share/moatly/llm/key
runtime          auto (podman)               default
agent            goose                       default
workdir          ro                          default
profiles         (none)                      default
remote_approved  (none)                      default

To change a value, edit the settings file. Fields that widen the
sandbox (profiles, workdir, remote_approved) can be set only there.
```

`llm.key` shows only whether the key is saved (and its mode if others can read it), never the key. `moatly config --json` prints `{"files": {...}, "values": [{"name", "value", "source"}]}`.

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

**Fields that widen the sandbox (`profiles`, `workdir`, `llm.remote_approved`) can be changed only in the settings file**, not with environment variables.

### LLM outside this machine

If `llm.url` is not `localhost`, `127.0.0.1` or `::1`, your data is sent to that server.
moatly refuses to start unless `llm.remote_approved` in `config.yaml` is exactly the same URL as `llm.url`. A person has to write it there.

moatly asks the URL for `/api/version` for 3 seconds. If it answers with a version, moatly treats it as Ollama; if it answers otherwise, as an OpenAI-compatible API. If it cannot reach the URL, moatly does not start.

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
- **Files changed with `--rw`.** With `--rw`, the agent can change any file in the work folder, including `.git/hooks`, `.git/config`, build scripts and `Makefile`. Those run on your machine, outside the sandbox, when you later run git or a build there. Review what an `--rw` run changed as you would review someone else's code, before you use it.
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
| Podman on Linux | Expected to work, but not supported yet. moatly relabels the mounted folders for SELinux and, when Podman is rootless, maps your user to the agent's user (see [Linux (Fedora)](#linux-fedora)). With rootful Podman, the relay cannot reach an LLM that listens only on `127.0.0.1` |
| Docker on Linux | Not supported. The relay could reach an LLM on the host's `127.0.0.1` only with the host's whole network (`--network host`), which widens the sandbox (see [Linux (Fedora)](#linux-fedora)). moatly does not stop you from using it, but then the relay cannot reach an LLM that listens only on `127.0.0.1`, and with SELinux enabled the agent may not be able to read the work folder, because Docker mounts are not relabeled |
| Apple container | Not supported in the first release. The sandbox can be built, but its rules live inside the same kernel as the agent and there is no seccomp, so it is weaker than Podman or Docker. See [docs/design.md](docs/design.md#runtimes) |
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

The integration tests run the real sandbox with Podman, or with Docker when `MOATLY_RUNTIME=docker` is set. They use a temporary settings file (`MOATLY_CONFIG`) and data folder (`XDG_DATA_HOME`), so your own settings are not touched. The tests are in `tests/integration/`: Go tests, and [testscript](https://pkg.go.dev/github.com/rogpeppe/go-internal/testscript) files in `tests/integration/testdata/`. They build moatly themselves. The network test expects Ollama on `127.0.0.1:11434`; on a machine without Ollama, see the stand-in in `tests/fake-ollama.conf`.

```sh
make integration   # all three below
make integration-docker  # the same with Docker (MOATLY_RUNTIME=docker)
make test-net      # net_test.go: what the agent can and cannot reach
make test-agent    # testdata/agent.txtar: the agent's container: tools, permissions, read-only image
make test-workdir  # testdata/workdir.txtar: work folder, conversation history, agent config, API key
```

They run with `go test -v`: each check is a subtest, a `# item:` line or a `batch add` line, and `go test` fails if any check fails. A known risk that is accepted is logged as `KNOWN`.

## License

[Apache License 2.0](LICENSE)
