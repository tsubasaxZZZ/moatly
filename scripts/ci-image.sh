#!/usr/bin/env bash
# scripts/ci-image.sh <キャッシュのフォルダ>: CI の VM に使う Fedora Cloud のイメージを落とし、確かめて、そのパスを出す。
#
# 確かめ方（キャッシュにあっても毎回やる。キャッシュの中身は信用しない）:
#   1. 鍵のファイル（fedora.gpg）を落とし、固定の指紋の鍵だけを取り出す
#   2. CHECKSUM を落とし、その鍵の署名を gpgv で確かめ、署名された本文だけを読む
#   3. 本文のイメージの SHA256 が、ここに固定した値と同じか
#   4. イメージ（キャッシュになければ落とす）の SHA256 がその値と同じか。違えば捨てて落とし直す
# 版を変えるときは、下の 4 つの値（版・CHECKSUM の名前・SHA256・鍵の指紋）を一緒に変える。
# MOATLY_CI_* はテスト（tests/ci-image.sh）が偽のリリースを指すためのもの。
set -eu
[ $# -eq 1 ] || { echo "usage: scripts/ci-image.sh <cache-dir>" >&2; exit 2; }
CACHE="$1"
BASE="${MOATLY_CI_IMAGE_BASE:-https://download.fedoraproject.org/pub/fedora/linux/releases/45/Cloud/x86_64/images}"
IMAGE="${MOATLY_CI_IMAGE:-Fedora-Cloud-Base-Generic-45-1.4.x86_64.qcow2}"
CHECKSUM="${MOATLY_CI_CHECKSUM:-Fedora-Cloud-45-1.4-x86_64-CHECKSUM}"
IMAGE_SHA256="${MOATLY_CI_IMAGE_SHA256:-50bdc5e70f6a24f540932d15411c1c6ae9fcfa40fb990d876d83c5cc823b2ad0}"
KEY_URL="${MOATLY_CI_KEY_URL:-https://fedoraproject.org/fedora.gpg}"
KEY_FPR="${MOATLY_CI_KEY_FPR:-4F50A6114CD5C6976A7F1179655A4B02F577861E}" # Fedora (45) <fedora-45-primary@fedoraproject.org>

if command -v sha256sum >/dev/null; then sha() { sha256sum "$1" | cut -d' ' -f1; }; else sha() { shasum -a 256 "$1" | cut -d' ' -f1; }; fi
fetch() { curl -fsSL --retry 3 -o "$2" "$1"; }
die() { echo "ci-image: $*" >&2; exit 1; }

WORK="$(mktemp -d)"; trap 'rm -rf "$WORK"' EXIT
export GNUPGHOME="$WORK/gnupg"; mkdir -m 700 "$GNUPGHOME"

fetch "$KEY_URL" "$WORK/keys.gpg" || die "could not download $KEY_URL"
gpg --batch --quiet --import "$WORK/keys.gpg" 2>/dev/null || die "could not read the keys in $KEY_URL"
gpg --batch --with-colons --fingerprint "$KEY_FPR" 2>/dev/null | grep -q "^fpr:::::::::$KEY_FPR:" \
  || die "the key $KEY_FPR is not in $KEY_URL"
gpg --batch --export "$KEY_FPR" > "$WORK/key.gpg"

fetch "$BASE/$CHECKSUM" "$WORK/CHECKSUM" || die "could not download $BASE/$CHECKSUM"
# 署名された本文は標準出力で受ける。GnuPG 2.5.21〜2.5.24 の gpgv は、--output にファイルを渡すと
# <file>.part に書いたまま名前を戻さない（https://dev.gnupg.org/T8540）
gpgv --keyring "$WORK/key.gpg" --output - "$WORK/CHECKSUM" >"$WORK/CHECKSUM.signed" 2>"$WORK/gpgv.log" \
  || { cat "$WORK/gpgv.log" >&2; die "$CHECKSUM is not signed by $KEY_FPR"; }
listed="$(sed -n "s/^SHA256 ($IMAGE) = \([0-9a-f]\{64\}\)\$/\1/p" "$WORK/CHECKSUM.signed")"
[ "$listed" = "$IMAGE_SHA256" ] || die "the SHA256 of $IMAGE in $CHECKSUM ($listed) is not the pinned $IMAGE_SHA256"

mkdir -p "$CACHE"
if [ -f "$CACHE/$IMAGE" ] && [ "$(sha "$CACHE/$IMAGE")" = "$IMAGE_SHA256" ]; then
  echo "ci-image: using the cached $IMAGE (SHA256 checked)" >&2
else
  rm -f "$CACHE/$IMAGE"
  fetch "$BASE/$IMAGE" "$CACHE/$IMAGE.part" || { rm -f "$CACHE/$IMAGE.part"; die "could not download $BASE/$IMAGE"; }
  got="$(sha "$CACHE/$IMAGE.part")"
  [ "$got" = "$IMAGE_SHA256" ] || { rm -f "$CACHE/$IMAGE.part"; die "the SHA256 of the downloaded $IMAGE ($got) is not $IMAGE_SHA256"; }
  mv -f "$CACHE/$IMAGE.part" "$CACHE/$IMAGE"
  echo "ci-image: downloaded $IMAGE (signature and SHA256 checked)" >&2
fi
echo "$CACHE/$IMAGE"
