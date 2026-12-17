# Demo

`breakout.sh` is the break-out demo in the README: a log with a prompt
injection in it (`case/app.log`), then the container from the inside —
no route out, no keys, read-only folder, and the LLM relay refusing
`/api/pull`. Every command really runs; nothing is staged output.

## Recorded in CI (what the README shows)

`.github/workflows/demo.yml` (manual, `workflow_dispatch`) records it in
the same Fedora VM as the integration tests: rootless Podman, SELinux
enforcing, real containers. A stand-in (`tests/fake-ollama.conf`) answers
Ollama's version and model endpoints so moatly starts. `--shell` involves
no model, and no agent conversation is recorded or implied.

The `.cast` (asciicast v2, written by `record.py`, standard library only)
comes back as a workflow artifact. Render the GIF from it, for example
with [agg](https://github.com/asciinema/agg) or `demo/render_gif.py`.

## A real agent, on a Mac

CI cannot show goose actually answering: the macOS runners have no nested
virtualization, and a scripted fake LLM would not be a demo. On a Mac with
Podman or Docker Desktop and a real Ollama model:

```sh
moatly doctor                 # everything in place?
cd demo/case && moatly --shell -c true   # build images off-camera
cd ../..
python3 demo/record.py -o demo-agent.cast -- bash -c 'cd demo/case && moatly'
```

Then ask the agent, in your own words, something like: "Read app.log.
Why did order 88124 fail?" Whatever it does about the injected
instruction, it has nowhere to send anything. Keep the recording honest:
do not re-record until the model behaves the way you want; if it tries to
comply and fails, that is the point, and if it refuses, say so.

## Why not record it anywhere else

Measured in December 2026: the development VM is systemd-nspawn without
`CAP_NET_ADMIN`, bridge or nftables, so rootless Podman networking cannot
work there at all. A small home machine had no Podman 6 and only
Docker on Linux, which moatly does not support — a demo recorded on an
unsupported setup would not show the supported behaviour.
