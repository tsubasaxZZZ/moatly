#!/usr/bin/env bash
# scripts/demo-in-vm.sh: CI の Fedora VM の中で、README の脱出デモを実録画する。
# rootless Podman の実コンテナに対して demo/breakout.sh を流し、asciicast を
# $HOME/demo.cast に書く。LLM は tests/fake-ollama.conf の代役（--shell に
# モデルは関与しない。エージェントの会話は録らない）。使い捨て VM 専用。
set -u
cd "$(dirname "$0")/.."
FAKE_OLLAMA_IMAGE=docker.io/library/nginx@sha256:3bcf852aed06467cf075c6105892e4d5a6ebbbafa0ce22d35062db9e90ddef4c
echo "== VM: $(cat /etc/fedora-release), SELinux $(getenforce)"
out="$(sudo dnf install -y -q golang make python3 2>&1)" || { printf "%s\n" "$out" | tail -n 20; exit 1; }
echo "   $(podman --version), $(go version)"
podman rm -f fake-ollama >/dev/null 2>&1
podman run -d --rm --name fake-ollama --network host \
  -v "$PWD/tests/fake-ollama.conf:/etc/nginx/conf.d/default.conf:ro,Z" "$FAKE_OLLAMA_IMAGE" >/dev/null || exit 1
for _ in $(seq 1 40); do curl -sf http://127.0.0.1:11434/api/version >/dev/null && break; sleep 0.25; done
curl -sf http://127.0.0.1:11434/api/version >/dev/null || { echo "fake Ollama does not answer"; exit 1; }
go build -o "$HOME/moatly-bin" ./cmd/moatly || exit 1
export MOATLY_BIN="$HOME/moatly-bin"
echo "== pre-warming images (not recorded)"
( cd demo/case && "$MOATLY_BIN" --shell -c true ) || { echo "pre-warm failed"; exit 1; }
echo "== recording"
python3 demo/record.py -o "$HOME/demo.cast" -- bash demo/breakout.sh
rc=$?
echo "== recorded rc=$rc size=$(wc -c < "$HOME/demo.cast")"
exit $rc
