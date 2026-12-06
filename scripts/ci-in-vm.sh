#!/usr/bin/env bash
# scripts/ci-in-vm.sh: CI の Fedora の VM の中で流す。テストに要るものを入れ、偽物の Ollama を 127.0.0.1:11434 に立て、
# make integration（rootless の Podman）を流す。scripts/ci-vm.sh がリポジトリを送ってから呼ぶ。
# 使い捨ての VM の中だけで動かす（dnf でパッケージを入れる）。手元のマシンでは流さない。
set -u
cd "$(dirname "$0")/.."
FAKE_OLLAMA_IMAGE=docker.io/library/nginx@sha256:3bcf852aed06467cf075c6105892e4d5a6ebbbafa0ce22d35062db9e90ddef4c # 1.29-alpine（amd64）

echo "== VM: $(cat /etc/fedora-release), $(uname -r), SELinux $(getenforce), $(nproc) CPUs, $(free -g | awk '/^Mem:/{print $2}') GiB, / $(df -h / | awk 'NR==2 {print $2 " (" $4 " free)"}')"
out="$(sudo dnf install -y -q golang make 2>&1)" || { printf "%s\n" "$out" | tail -n 20; echo "dnf install failed"; exit 1; }
echo "   $(podman --version), $(go version)"

podman rm -f fake-ollama >/dev/null 2>&1
podman run -d --rm --name fake-ollama --network host \
  -v "$PWD/tests/fake-ollama.conf:/etc/nginx/conf.d/default.conf:ro,Z" "$FAKE_OLLAMA_IMAGE" >/dev/null \
  || { echo "could not start the fake Ollama"; exit 1; }
for _ in $(seq 1 40); do curl -sf http://127.0.0.1:11434/api/version >/dev/null && break; sleep 0.25; done
curl -sf http://127.0.0.1:11434/api/version >/dev/null || { echo "the fake Ollama does not answer"; exit 1; }

# 結合テスト（go test -tags integration）。1 つの項目が落ちても、残りも流して全部の結果を出す
make integration
rc=$?
echo "== VM: / after the tests: $(df -h / | awk 'NR==2 {print $3 " used, " $4 " free"}')"
exit $rc
