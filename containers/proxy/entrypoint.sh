#!/bin/sh
# moatly-proxy の tinyproxy の設定を作って起動する。環境変数は moatly が渡す:
#   ALLOW_SUBNET     受け付けるサブネット（エージェントがいる moatly-internal）。環境ごとに割り当てが違うので起動時に受け取る
#   MOATLY_EGRESS   外へ出てよい宛先（host:443 を空白区切り）。空なら、どこにも出さない（FilterDefaultDeny）
set -eu
: "${ALLOW_SUBNET:?ALLOW_SUBNET is not set (start this container with moatly)}"

umask 077
: > /tmp/allowlist
for e in ${MOATLY_EGRESS:-}; do
  # moatly が確かめた形（英小文字・数字・. と -、ポートは 443）だけを受け付ける。正規表現として安全に書くため
  case "$e" in
    *[!a-z0-9.:-]*|*:*:*|:*) echo "moatly-proxy: invalid egress entry: $e" >&2; exit 1 ;;
    *:443) ;;
    *) echo "moatly-proxy: egress must be host:443: $e" >&2; exit 1 ;;
  esac
  printf '^%s$\n' "$(printf '%s' "$e" | sed 's/\./\\./g')" >> /tmp/allowlist
done

{ cat /etc/tinyproxy/tinyproxy.conf; echo "Allow $ALLOW_SUBNET"; } > /tmp/tinyproxy.conf
exec tinyproxy -d -c /tmp/tinyproxy.conf
