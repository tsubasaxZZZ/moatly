#!/usr/bin/env bash
# scripts/ci-image.sh（CI の VM のイメージを落として確かめる）のテスト。ネットワークに触らない。
# 一時の鍵で署名した偽の CHECKSUM と偽のイメージを file:// に置き、MOATLY_CI_* で差し替えて流す。
# 本物の値（URL・鍵の指紋・SHA256）はスクリプトに固定してあり、CI はそれを使う。
#
# テストリスト
# - [x] 署名が正しく、SHA256 が固定の値と CHECKSUM の両方に合えば、イメージのパスを出して 0 で終わる
# - [x] 鍵のファイルに固定の指紋の鍵が無ければ止まる（別の鍵で署名した CHECKSUM を通さない）
# - [x] CHECKSUM の署名が壊れていれば止まり、イメージを残さない
# - [x] CHECKSUM の SHA256 が固定の値と違えば止まる
# - [x] 落としたイメージの SHA256 が違えば止まり、イメージを残さない
# - [x] キャッシュのイメージが正しければ落とし直さない（ネットワークに触らない）
# - [x] キャッシュのイメージが壊れていれば（中身を信用しない）落とし直して確かめる
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd -P)"
command -v gpg >/dev/null || { echo "gpg が要ります"; exit 2; }
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
fail=0
pass() { echo "PASS  $1"; }
ng() { echo "FAIL  $1"; echo "      ↳ $(printf '%s' "$2" | tail -c 400)"; fail=1; }
if command -v sha256sum >/dev/null; then sha() { sha256sum "$1" | cut -d' ' -f1; }; else sha() { shasum -a 256 "$1" | cut -d' ' -f1; }; fi

# 鍵を 2 つ作る（good: 固定の指紋として使う、evil: 別の鍵）
export GNUPGHOME="$TMP/gnupg"; mkdir -m 700 "$GNUPGHOME"
for who in good evil; do
  gpg --batch --quiet --pinentry-mode loopback --passphrase '' --quick-gen-key "$who@example.invalid" rsa2048 sign never 2>/dev/null
done
fpr() { gpg --with-colons --fingerprint "$1@example.invalid" | awk -F: '$1=="fpr"{print $10; exit}'; }
GOOD="$(fpr good)"
REL="$TMP/release"; mkdir -p "$REL"
gpg --armor --export "good@example.invalid" > "$REL/keys.gpg"
gpg --armor --export "evil@example.invalid" > "$REL/evil.gpg"
printf 'fake qcow2\n' > "$REL/img.qcow2"
IMG_SHA="$(sha "$REL/img.qcow2")"
# sign_checksum <鍵> <SHA256>: CHECKSUM を作り、その鍵で clearsign する
sign_checksum() {
  printf '# img.qcow2: 11 bytes\nSHA256 (img.qcow2) = %s\n' "$2" \
    | gpg --batch --quiet --pinentry-mode loopback --passphrase '' --local-user "$1@example.invalid" --clearsign > "$REL/CHECKSUM"
}
unset GNUPGHOME # スクリプトは自分の一時の鍵束を使う

# run <キャッシュ>: 差し替えた値でスクリプトを流す
run() {
  MOATLY_CI_IMAGE_BASE="file://$REL" MOATLY_CI_IMAGE=img.qcow2 MOATLY_CI_CHECKSUM=CHECKSUM \
  MOATLY_CI_KEY_URL="file://$REL/${KEYFILE:-keys.gpg}" MOATLY_CI_KEY_FPR="$GOOD" MOATLY_CI_IMAGE_SHA256="${PINNED:-$IMG_SHA}" \
    "$ROOT/scripts/ci-image.sh" "$1"
}

GNUPGHOME="$TMP/gnupg" sign_checksum good "$IMG_SHA"
out="$(run "$TMP/c1" 2>&1)"; rc=$?
[ $rc -eq 0 ] && [ "$(printf '%s\n' "$out" | tail -n 1)" = "$TMP/c1/img.qcow2" ] && [ -f "$TMP/c1/img.qcow2" ] \
  && pass "正しければイメージのパスを出して 0 で終わる" || ng "正しければイメージのパスを出して 0 で終わる（${rc}）" "$out"

out="$(KEYFILE=evil.gpg run "$TMP/c2" 2>&1)"; rc=$?
[ $rc -ne 0 ] && [ ! -e "$TMP/c2/img.qcow2" ] && pass "鍵のファイルに固定の指紋の鍵が無ければ止まる" || ng "鍵のファイルに固定の指紋の鍵が無ければ止まる" "$out"

GNUPGHOME="$TMP/gnupg" sign_checksum evil "$IMG_SHA"
command cp -f "$REL/evil.gpg" "$REL/both.gpg"; cat "$REL/keys.gpg" >> "$REL/both.gpg"
out="$(KEYFILE=both.gpg run "$TMP/c3" 2>&1)"; rc=$?
[ $rc -ne 0 ] && [ ! -e "$TMP/c3/img.qcow2" ] && pass "固定の指紋でない鍵の署名なら止まり、イメージを残さない" || ng "固定の指紋でない鍵の署名なら止まる" "$out"

GNUPGHOME="$TMP/gnupg" sign_checksum good "$IMG_SHA"
sed -i.bak 's/^SHA256 (img.qcow2) = ./SHA256 (img.qcow2) = 0/' "$REL/CHECKSUM"
out="$(run "$TMP/c4" 2>&1)"; rc=$?
[ $rc -ne 0 ] && [ ! -e "$TMP/c4/img.qcow2" ] && pass "署名が壊れていれば止まり、イメージを残さない" || ng "署名が壊れていれば止まる" "$out"

ZERO="0000000000000000000000000000000000000000000000000000000000000000"
GNUPGHOME="$TMP/gnupg" sign_checksum good "$ZERO"
out="$(PINNED="$IMG_SHA" run "$TMP/c5" 2>&1)"; rc=$?
[ $rc -ne 0 ] && pass "CHECKSUM の SHA256 が固定の値と違えば止まる" || ng "CHECKSUM の SHA256 が固定の値と違えば止まる" "$out"
out="$(PINNED="$ZERO" run "$TMP/c6" 2>&1)"; rc=$?
[ $rc -ne 0 ] && [ ! -e "$TMP/c6/img.qcow2" ] && pass "落としたイメージの SHA256 が違えば止まり、イメージを残さない" || ng "落としたイメージの SHA256 が違えば止まる" "$out"

GNUPGHOME="$TMP/gnupg" sign_checksum good "$IMG_SHA"
command mv -f "$REL/img.qcow2" "$REL/img.qcow2.away" # 落とそうとすれば失敗する
out="$(run "$TMP/c1" 2>&1)"; rc=$?
[ $rc -eq 0 ] && [ "$(printf '%s\n' "$out" | tail -n 1)" = "$TMP/c1/img.qcow2" ] \
  && pass "キャッシュのイメージが正しければ落とし直さない" || ng "キャッシュのイメージが正しければ落とし直さない" "$out"
command mv -f "$REL/img.qcow2.away" "$REL/img.qcow2"

printf 'tampered\n' > "$TMP/c1/img.qcow2"
out="$(run "$TMP/c1" 2>&1)"; rc=$?
[ $rc -eq 0 ] && [ "$(sha "$TMP/c1/img.qcow2")" = "$IMG_SHA" ] \
  && pass "キャッシュのイメージが壊れていれば落とし直す" || ng "キャッシュのイメージが壊れていれば落とし直す" "$out"
exit $fail
