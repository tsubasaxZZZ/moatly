#!/bin/sh
# Install moatly from GitHub Releases.
#
#   curl -fsSL https://raw.githubusercontent.com/tsubasaxZZZ/moatly/main/install.sh | sh
#
# Settings (environment variables):
#   MOATLY_VERSION      version to install, such as v0.1.0 (default: the latest release)
#   MOATLY_INSTALL_DIR  where to put the binary (default: ~/.local/bin)
#
# The script never uses sudo and installs nothing else.
set -eu

REPO="tsubasaxZZZ/moatly"
BASE="${MOATLY_DOWNLOAD_BASE:-https://github.com/$REPO/releases}"
INSTALL_DIR="${MOATLY_INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${MOATLY_VERSION:-}"

say() { printf '%s\n' "$*"; }
die() { printf 'moatly install: %s\n' "$*" >&2; exit 1; }

detect_os() {
  case "$(uname -s)" in
    Darwin) echo darwin ;;
    Linux) echo linux ;;
    *) die "unsupported OS: $(uname -s) (supported: macOS, Linux)" ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64 | amd64) echo amd64 ;;
    arm64 | aarch64) echo arm64 ;;
    *) die "unsupported architecture: $(uname -m) (supported: amd64, arm64)" ;;
  esac
}

# download <url> <file>
download() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  else
    die "curl or wget is required"
  fi
}

# sha256_of <file>
sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | cut -d ' ' -f 1
  else
    die "sha256sum or shasum is required to check the download"
  fi
}

# verify <dir> <archive>: stop unless the archive matches its line in checksums.txt
verify() {
  want="$(awk -v f="$2" '$2 == f || $2 == "*" f { print $1; exit }' "$1/checksums.txt")"
  [ -n "$want" ] || die "$2 is not listed in checksums.txt; not installing"
  got="$(sha256_of "$1/$2")"
  [ "$want" = "$got" ] || die "SHA256 mismatch for $2 (expected $want, got $got); not installing"
}

# path_hint <dir>: tell how to add the folder to PATH when it is not there
path_hint() {
  case ":$PATH:" in *":$1:"*) return 0 ;; esac
  case "$1" in
    "$HOME"/*) shown="\$HOME/${1#"$HOME"/}" ;;
    *) shown="$1" ;;
  esac
  say ""
  say "$1 is not in your PATH. Add it, for example in ~/.zshrc or ~/.bashrc:"
  say "  export PATH=\"$shown:\$PATH\""
}

# has_runtime: Podman or Docker is on PATH or where moatly also looks for it
# (internal/runtime/find.go). MOATLY_TEST_ROOT is only for tests/install.sh.
has_runtime() {
  root="${MOATLY_TEST_ROOT:-}"
  command -v podman >/dev/null 2>&1 && return 0
  command -v docker >/dev/null 2>&1 && return 0
  # Podman's own macOS installer
  [ -x "$root/opt/podman/bin/podman" ] && return 0
  # Docker Desktop on macOS: the per-user location, and inside the app
  [ -x "$HOME/.docker/bin/docker" ] && return 0
  [ -x "$root/Applications/Docker.app/Contents/Resources/bin/docker" ] && return 0
  return 1
}

# prereq_hint: moatly needs Podman or Docker, and a local LLM through Ollama is the default.
# Only tell how to get them; never install them.
prereq_hint() {
  os="$1"
  if ! has_runtime; then
    say ""
    say "Neither Podman nor Docker was found. moatly runs the agent in containers. Install one of them:"
    if [ "$os" = darwin ]; then
      say "  Podman: brew install podman && podman machine init --rootful && podman machine start"
      say "  Docker: Docker Desktop, https://docs.docker.com/desktop/setup/install/mac-install/"
    else
      say "  Podman: sudo dnf install podman    (Fedora; use your distribution's package manager)"
      say "  Docker: https://docs.docker.com/engine/install/"
    fi
  fi
  if ! command -v ollama >/dev/null 2>&1; then
    say ""
    say "Ollama was not found. It runs the LLM on this machine (the default). Install it:"
    if [ "$os" = darwin ]; then
      say "  brew install ollama"
    else
      say "  see https://ollama.com/download"
    fi
  fi
}

main() {
  os="$(detect_os)"
  arch="$(detect_arch)"
  archive="moatly_${os}_${arch}.tar.gz"
  if [ -n "$VERSION" ]; then
    case "$VERSION" in v*) ;; *) VERSION="v$VERSION" ;; esac
    url="$BASE/download/$VERSION"
  else
    url="$BASE/latest/download"
  fi

  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 1' HUP INT TERM

  say "Downloading $archive (${VERSION:-latest}) ..."
  download "$url/$archive" "$tmp/$archive" || die "could not download $url/$archive"
  download "$url/checksums.txt" "$tmp/checksums.txt" || die "could not download $url/checksums.txt"
  verify "$tmp" "$archive"

  tar -xzf "$tmp/$archive" -C "$tmp" moatly || die "could not extract $archive"
  mkdir -p "$INSTALL_DIR" || die "could not create $INSTALL_DIR (set MOATLY_INSTALL_DIR to a folder you can write to)"
  cp "$tmp/moatly" "$INSTALL_DIR/moatly.tmp" || die "could not write to $INSTALL_DIR (set MOATLY_INSTALL_DIR to a folder you can write to)"
  chmod 755 "$INSTALL_DIR/moatly.tmp"
  mv -f "$INSTALL_DIR/moatly.tmp" "$INSTALL_DIR/moatly"
  say "Installed moatly to $INSTALL_DIR/moatly"
  path_hint "$INSTALL_DIR"
  prereq_hint "$os"
}

main "$@"
