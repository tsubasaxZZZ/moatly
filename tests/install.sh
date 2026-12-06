#!/usr/bin/env bash
# install.sh（1 行のインストーラー）のテスト。ネットワークにもランタイムにも触らない。
# 偽のリリース（一時のフォルダ）を MOATLY_DOWNLOAD_BASE（file://）で指し、
# PATH を最小の道具と偽物（uname・sudo・wget）だけにして、sh と dash（あれば）の両方で流す。
#
# テストリスト
# - [x] 正しいアーカイブなら、最新の版が ~/.local/bin に入り、動く
# - [x] MOATLY_VERSION で指定した版が入る
# - [x] MOATLY_INSTALL_DIR で置き場所を変えられる
# - [x] SHA256 が違えば入らず、失敗で終わる
# - [x] checksums.txt にアーカイブの行が無ければ入らず、失敗で終わる
# - [x] 知らない OS なら止まる
# - [x] 知らないアーキテクチャなら止まる
# - [x] x86_64・aarch64 を amd64・arm64 と読む（Linux）
# - [x] sudo を呼ばない
# - [x] curl が無くても wget で落とせる
# - [x] curl も wget も無ければ止まる
# - [x] 置き場所が PATH に無ければ、足し方を案内する
# - [x] 置き場所が PATH にあれば、足し方の案内を出さない
# - [x] Podman・Ollama が無ければ、入れ方を案内する（入れはしない）
# - [x] PATH に無くても /opt/podman/bin に Podman があれば案内しない
# - [x] Docker が PATH にあれば、コンテナのランタイムの案内を出さない
# - [x] Docker が ~/.docker/bin にあれば案内しない（Docker Desktop のユーザー向けの置き場所）
# - [x] Docker が Docker.app の中にあれば案内しない
# - [x] Podman も Docker も無ければ、両方の入れ方を案内する
#   （/opt/podman と /Applications はホストのものを見ないよう、MOATLY_TEST_ROOT で偽のルートに向ける）
# - [x] 落とせない版（無い版）なら失敗で終わる
# - [x] 一時のフォルダを残さない
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd -P)"
INSTALLER="$ROOT/install.sh"
TMP="$(cd "$(mktemp -d)" && pwd -P)"
trap 'rm -rf "$TMP"' EXIT
fail=0

# --- 偽のリリース ---------------------------------------------------------
# <rel>/latest/download/<file> と <rel>/download/<tag>/<file>（GitHub Releases と同じ形）
make_release() { # make_release <tag> <dir>
  local tag="$1" dir="$2" os arch work
  mkdir -p "$dir"
  for os in darwin linux; do
    for arch in amd64 arm64; do
      work="$TMP/work-$tag-$os-$arch"
      mkdir -p "$work"
      printf '#!/bin/sh\necho "moatly %s %s/%s"\n' "$tag" "$os" "$arch" >"$work/moatly"
      chmod 755 "$work/moatly"
      echo "license" >"$work/LICENSE"
      (cd "$work" && tar -czf "$dir/moatly_${os}_${arch}.tar.gz" moatly LICENSE)
    done
  done
  # shasum は macOS に、sha256sum は Linux（shasum の無いものもある）にある
  if command -v sha256sum >/dev/null 2>&1; then
    (cd "$dir" && sha256sum moatly_*.tar.gz >checksums.txt)
  else
    (cd "$dir" && shasum -a 256 moatly_*.tar.gz >checksums.txt)
  fi
}
REL="$TMP/release"
make_release v0.2.0 "$REL/latest/download"
make_release v0.2.0 "$REL/download/v0.2.0"
make_release v0.1.0 "$REL/download/v0.1.0"
BASE="file://$REL"

# --- 最小の PATH ----------------------------------------------------------
# 道具はリンクで置き、uname・sudo・wget は偽物にする。sudo が呼ばれたら印を残す。
TOOLS="$TMP/tools"
mkdir -p "$TOOLS"
for t in sh cat chmod cp mv rm mkdir mktemp tar gzip grep sed awk tr cut head dirname basename \
         shasum sha256sum curl perl env printf test id ls; do
  p="$(command -v "$t" 2>/dev/null || true)"
  case "$p" in /*) ln -s "$p" "$TOOLS/$t" ;; esac
done
fake() { # fake <name> <body>
  printf '#!/bin/sh\n%s\n' "$2" >"$TOOLS/$1"
  chmod 755 "$TOOLS/$1"
}
fake sudo 'echo called >>"$SUDO_LOG"; exit 1'
fake uname 'case "$1" in -s) echo "${FAKE_OS:-Darwin}" ;; -m) echo "${FAKE_ARCH:-arm64}" ;; *) echo "${FAKE_OS:-Darwin}" ;; esac'
# wget の偽物: file:// だけを扱う（-q -O <out> <url> の形）
fake wget 'out=""; url=""
while [ $# -gt 0 ]; do case "$1" in -O) out="$2"; shift 2 ;; -*) shift ;; *) url="$1"; shift ;; esac; done
src="${url#file://}"; [ -f "$src" ] || exit 8
if [ "$out" = "-" ]; then cat "$src"; else cat "$src" >"$out"; fi'
NOCURL="$TMP/nocurl"
mkdir -p "$NOCURL"
for f in "$TOOLS"/*; do [ "$(basename "$f")" = curl ] || ln -s "$f" "$NOCURL/$(basename "$f")"; done
NODL="$TMP/nodl"
mkdir -p "$NODL"
for f in "$NOCURL"/*; do [ "$(basename "$f")" = wget ] || ln -s "$f" "$NODL/$(basename "$f")"; done
EXTRA="$TMP/extra" # podman・ollama の偽物を置く場所
mkdir -p "$EXTRA"
fake_in() { mkdir -p "$1"; printf '#!/bin/sh\nexit 0\n' >"$1/$2"; chmod 755 "$1/$2"; }
# install.sh が見るホストの決まった場所（/opt/podman/bin・/Applications/Docker.app）を、偽のルートに向ける
EMPTYROOT="$TMP/emptyroot"
mkdir -p "$EMPTYROOT"
PODROOT="$TMP/podroot"
fake_in "$PODROOT/opt/podman/bin" podman
APPROOT="$TMP/approot"
fake_in "$APPROOT/Applications/Docker.app/Contents/Resources/bin" docker

# --- 実行と確かめ ---------------------------------------------------------
# run <shell> [VAR=値...]: 一時の HOME で install.sh を流す。$OUT・$RC・$H に結果を置く
run() {
  local shell="$1"; shift
  H="$TMP/home-$RANDOM$RANDOM"
  mkdir -p "$H/tmp"
  OUT="$(env -i HOME="$H" TMPDIR="$H/tmp" PATH="$TOOLS" SUDO_LOG="$H/sudo.log" \
           MOATLY_DOWNLOAD_BASE="$BASE" MOATLY_TEST_ROOT="$EMPTYROOT" "$@" "$shell" "$INSTALLER" 2>&1)"
  RC=$?
}
pass() { echo "PASS  [$SH_NAME] $1"; }
ng() { echo "FAIL  [$SH_NAME] $1"; echo "      ↳ rc=$RC $(printf '%s' "$OUT" | head -c 400)"; fail=1; }
has() { case "$OUT" in *"$1"*) return 0 ;; esac; return 1; }

suite() {
  local SH="$1"
  SH_NAME="$(basename "$SH")"

  run "$SH"
  if [ $RC -eq 0 ] && [ "$("$H/.local/bin/moatly")" = "moatly v0.2.0 darwin/arm64" ]; then
    pass "正しいアーカイブなら最新の版が ~/.local/bin に入る"
  else ng "正しいアーカイブなら最新の版が ~/.local/bin に入る"; fi

  if [ -z "$(ls -A "$H/tmp")" ]; then pass "一時のフォルダを残さない"; else ng "一時のフォルダを残さない"; fi

  run "$SH" MOATLY_VERSION=v0.1.0
  if [ $RC -eq 0 ] && [ "$("$H/.local/bin/moatly")" = "moatly v0.1.0 darwin/arm64" ]; then
    pass "MOATLY_VERSION で指定した版が入る"
  else ng "MOATLY_VERSION で指定した版が入る"; fi

  run "$SH" MOATLY_VERSION=0.1.0
  if [ $RC -eq 0 ] && [ "$("$H/.local/bin/moatly")" = "moatly v0.1.0 darwin/arm64" ]; then
    pass "MOATLY_VERSION は v を省いてもよい"
  else ng "MOATLY_VERSION は v を省いてもよい"; fi

  run "$SH" MOATLY_VERSION=v9.9.9
  if [ $RC -ne 0 ] && [ ! -e "$H/.local/bin/moatly" ]; then pass "無い版なら失敗で終わる"; else ng "無い版なら失敗で終わる"; fi

  local dest="$TMP/dest-$SH_NAME/bin"
  run "$SH" MOATLY_INSTALL_DIR="$dest"
  if [ $RC -eq 0 ] && [ -x "$dest/moatly" ] && [ ! -e "$H/.local/bin/moatly" ]; then
    pass "MOATLY_INSTALL_DIR で置き場所を変えられる"
  else ng "MOATLY_INSTALL_DIR で置き場所を変えられる"; fi

  run "$SH" FAKE_OS=Linux FAKE_ARCH=x86_64
  if [ $RC -eq 0 ] && [ "$("$H/.local/bin/moatly")" = "moatly v0.2.0 linux/amd64" ]; then
    pass "Linux の x86_64 は linux/amd64 を入れる"
  else ng "Linux の x86_64 は linux/amd64 を入れる"; fi

  run "$SH" FAKE_OS=Linux FAKE_ARCH=aarch64
  if [ $RC -eq 0 ] && [ "$("$H/.local/bin/moatly")" = "moatly v0.2.0 linux/arm64" ]; then
    pass "Linux の aarch64 は linux/arm64 を入れる"
  else ng "Linux の aarch64 は linux/arm64 を入れる"; fi

  run "$SH" FAKE_OS=FreeBSD
  if [ $RC -ne 0 ] && has "FreeBSD" && [ ! -e "$H/.local/bin/moatly" ]; then
    pass "知らない OS なら止まる"
  else ng "知らない OS なら止まる"; fi

  run "$SH" FAKE_ARCH=riscv64
  if [ $RC -ne 0 ] && has "riscv64" && [ ! -e "$H/.local/bin/moatly" ]; then
    pass "知らないアーキテクチャなら止まる"
  else ng "知らないアーキテクチャなら止まる"; fi

  # SHA256 が違う: アーカイブを差し替えたリリース
  local bad="$TMP/bad-$SH_NAME"
  command cp -R "$REL" "$bad"
  printf 'tampered' | gzip >"$bad/latest/download/moatly_darwin_arm64.tar.gz"
  run "$SH" MOATLY_DOWNLOAD_BASE="file://$bad"
  if [ $RC -ne 0 ] && has "SHA256" && [ ! -e "$H/.local/bin/moatly" ]; then
    pass "SHA256 が違えば入らず失敗で終わる"
  else ng "SHA256 が違えば入らず失敗で終わる"; fi
  if [ -z "$(ls -A "$H/tmp")" ]; then pass "失敗しても一時のフォルダを残さない"; else ng "失敗しても一時のフォルダを残さない"; fi

  # checksums.txt にアーカイブの行が無い
  local noline="$TMP/noline-$SH_NAME"
  command cp -R "$REL" "$noline"
  grep -v darwin_arm64 "$REL/latest/download/checksums.txt" >"$noline/latest/download/checksums.txt"
  run "$SH" MOATLY_DOWNLOAD_BASE="file://$noline"
  if [ $RC -ne 0 ] && [ ! -e "$H/.local/bin/moatly" ]; then
    pass "checksums.txt に行が無ければ入らない"
  else ng "checksums.txt に行が無ければ入らない"; fi

  run "$SH"
  if [ ! -e "$H/sudo.log" ]; then pass "sudo を呼ばない（成功のとき）"; else ng "sudo を呼ばない（成功のとき）"; fi
  run "$SH" MOATLY_INSTALL_DIR=/usr/local/moatly-test-not-writable
  if [ ! -e "$H/sudo.log" ]; then pass "sudo を呼ばない（書けない置き場所のとき）"; else ng "sudo を呼ばない（書けない置き場所のとき）"; fi

  run "$SH" PATH="$NOCURL"
  if [ $RC -eq 0 ] && [ -x "$H/.local/bin/moatly" ]; then pass "curl が無くても wget で落とせる"; else ng "curl が無くても wget で落とせる"; fi

  run "$SH" PATH="$NODL"
  if [ $RC -ne 0 ] && has "curl" && has "wget"; then pass "curl も wget も無ければ止まる"; else ng "curl も wget も無ければ止まる"; fi

  run "$SH"
  if has 'export PATH="$HOME/.local/bin:$PATH"'; then pass "PATH に無ければ足し方を案内する"; else ng "PATH に無ければ足し方を案内する"; fi

  local inpath="$TMP/inpath-$SH_NAME"
  run "$SH" MOATLY_INSTALL_DIR="$inpath" PATH="$TOOLS:$inpath"
  if [ $RC -eq 0 ] && ! has "export PATH="; then pass "PATH にあれば足し方を案内しない"; else ng "PATH にあれば足し方を案内しない"; fi

  run "$SH"
  if has "Ollama"; then pass "Ollama が無ければ入れ方を案内する"; else ng "Ollama が無ければ入れ方を案内する"; fi
  if [ $RC -eq 0 ] && has "Podman" && has "Docker"; then
    pass "Podman も Docker も無ければ両方の入れ方を案内する"
  else ng "Podman も Docker も無ければ両方の入れ方を案内する"; fi

  # moatly 本体と同じ場所を探す（internal/runtime/find.go）
  run "$SH" MOATLY_TEST_ROOT="$PODROOT"
  if [ $RC -eq 0 ] && ! has "Podman" && ! has "Docker"; then
    pass "PATH に無くても /opt/podman/bin に Podman があれば案内しない"
  else ng "PATH に無くても /opt/podman/bin に Podman があれば案内しない"; fi

  fake_in "$EXTRA" docker
  run "$SH" PATH="$TOOLS:$EXTRA"
  if [ $RC -eq 0 ] && ! has "Podman" && ! has "Docker"; then
    pass "Docker が PATH にあれば案内しない"
  else ng "Docker が PATH にあれば案内しない"; fi
  rm -f "$EXTRA/docker"

  H="$TMP/home-dockerbin-$SH_NAME"
  fake_in "$H/.docker/bin" docker
  OUT="$(env -i HOME="$H" TMPDIR="$TMP" PATH="$TOOLS" MOATLY_DOWNLOAD_BASE="$BASE" \
           MOATLY_TEST_ROOT="$EMPTYROOT" "$SH" "$INSTALLER" 2>&1)"
  RC=$?
  if [ $RC -eq 0 ] && ! has "Podman" && ! has "Docker"; then
    pass "Docker が ~/.docker/bin にあれば案内しない"
  else ng "Docker が ~/.docker/bin にあれば案内しない"; fi

  run "$SH" MOATLY_TEST_ROOT="$APPROOT"
  if [ $RC -eq 0 ] && ! has "Podman" && ! has "Docker"; then
    pass "Docker が Docker.app の中にあれば案内しない"
  else ng "Docker が Docker.app の中にあれば案内しない"; fi

  fake_in "$EXTRA" podman
  fake_in "$EXTRA" ollama
  run "$SH" PATH="$TOOLS:$EXTRA"
  if [ $RC -eq 0 ] && ! has "Podman" && ! has "Ollama"; then
    pass "Podman・Ollama があれば案内しない"
  else ng "Podman・Ollama があれば案内しない"; fi
  rm -f "$EXTRA/podman" "$EXTRA/ollama"
}

[ -f "$INSTALLER" ] || { echo "FAIL  $INSTALLER がありません"; exit 1; }
suite /bin/sh
if command -v dash >/dev/null 2>&1; then suite "$(command -v dash)"; else echo "SKIP  dash がないので dash では流していない"; fi

if [ $fail -eq 0 ]; then echo "ALL PASS"; else echo "SOME FAILED"; fi
exit $fail
