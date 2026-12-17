#!/usr/bin/env bash
# scripts/ci-vm.sh <イメージ>: Fedora Cloud のイメージ（scripts/ci-image.sh で確かめたもの）から使い捨ての VM を KVM で起動し、
# このリポジトリを送って、VM の中で scripts/ci-in-vm.sh（make integration）を流す。終了コードはその結果。
# CI（GitHub の Linux のランナー）で使う。Linux と /dev/kvm、qemu-system-x86_64・qemu-img・ssh と、
# ISO を作る道具（cloud-localds・genisoimage・mkisofs・xorriso のどれか）が要る。
# イメージは書き換えない（上に重ねたディスクに書く）。VM の鍵はこのときだけのもの。
#   MOATLY_CI_VM_CPUS（既定: このマシンの CPU の数）・MOATLY_CI_VM_MEM（MiB。既定: このマシンのメモリの 3/4）
#   MOATLY_CI_VM_DISK（VM のディスクの大きさ。既定: 30G）・MOATLY_CI_VM_SSH_PORT（既定: 2222）
#   MOATLY_CI_VM_TMP（重ねたディスクなどを置く場所。既定: /var/tmp。/tmp は tmpfs（メモリ）のことがあり、
#   VM が書く分（数 GB）で溢れると、VM の中のディスクが I/O エラーになる）
#   MOATLY_CI_VM_MIN_FREE（その場所に要る空き。GiB。既定: 8）
set -u
[ $# -eq 1 ] || { echo "usage: scripts/ci-vm.sh <image.qcow2>" >&2; exit 2; }
IMAGE="$(cd "$(dirname "$1")" && pwd -P)/$(basename "$1")"
ROOT="$(cd "$(dirname "$0")/.." && pwd -P)"
CPUS="${MOATLY_CI_VM_CPUS:-$(nproc)}"
MEM="${MOATLY_CI_VM_MEM:-$(awk '/^MemTotal:/{printf "%d", $2 / 1024 * 3 / 4}' /proc/meminfo)}"
DISK="${MOATLY_CI_VM_DISK:-30G}"
PORT="${MOATLY_CI_VM_SSH_PORT:-2222}"
TMPBASE="${MOATLY_CI_VM_TMP:-/var/tmp}"
MIN_FREE="${MOATLY_CI_VM_MIN_FREE:-8}"
die() { echo "ci-vm: $*" >&2; exit 1; }

[ -f "$IMAGE" ] || die "no image: $1"
[ -r /dev/kvm ] && [ -w /dev/kvm ] || die "/dev/kvm is not usable (KVM is required)"
for c in qemu-system-x86_64 qemu-img ssh ssh-keygen; do command -v "$c" >/dev/null || die "$c is required"; done

# 重ねたディスクは VM が書くぶん大きくなる。起動の前に、置き場所の空きを確かめる
free_gib="$(df -Pk "$TMPBASE" | awk 'NR==2 {printf "%d", $4 / 1048576}')"
echo "ci-vm: $TMPBASE has $free_gib GiB free ($(df -PT "$TMPBASE" | awk 'NR==2 {print $2}'))"
[ "$free_gib" -ge "$MIN_FREE" ] || die "$TMPBASE needs at least $MIN_FREE GiB free for the VM disk"
WORK="$(mktemp -d "$TMPBASE/moatly-ci-vm.XXXXXX")"
QEMU_PID=""
cleanup() {
  [ -n "$QEMU_PID" ] && kill "$QEMU_PID" 2>/dev/null
  rm -rf "$WORK"
}
trap cleanup EXIT

# このときだけの鍵と、cloud-init の種（seed.iso）
ssh-keygen -q -t ed25519 -N '' -C moatly-ci -f "$WORK/id" || die "ssh-keygen failed"
cat > "$WORK/user-data" <<EOF
#cloud-config
users:
  - name: moatly
    sudo: ALL=(ALL) NOPASSWD:ALL
    shell: /bin/bash
    ssh_authorized_keys:
      - $(cat "$WORK/id.pub")
EOF
printf 'instance-id: moatly-ci\nlocal-hostname: moatly-ci\n' > "$WORK/meta-data"
if command -v cloud-localds >/dev/null; then
  cloud-localds "$WORK/seed.iso" "$WORK/user-data" "$WORK/meta-data"
elif command -v genisoimage >/dev/null; then
  genisoimage -quiet -output "$WORK/seed.iso" -volid cidata -joliet -rock "$WORK/user-data" "$WORK/meta-data"
elif command -v mkisofs >/dev/null; then
  mkisofs -quiet -output "$WORK/seed.iso" -volid cidata -joliet -rock "$WORK/user-data" "$WORK/meta-data"
elif command -v xorriso >/dev/null; then
  xorriso -as mkisofs -quiet -output "$WORK/seed.iso" -volid cidata -joliet -rock "$WORK/user-data" "$WORK/meta-data"
else
  die "cloud-localds, genisoimage, mkisofs or xorriso is required"
fi || die "could not make seed.iso"

qemu-img create -q -f qcow2 -b "$IMAGE" -F qcow2 "$WORK/disk.qcow2" "$DISK" || die "qemu-img failed"
echo "ci-vm: starting the VM ($CPUS CPUs, $MEM MiB, disk $DISK)"
qemu-system-x86_64 -machine q35,accel=kvm -cpu host -smp "$CPUS" -m "$MEM" \
  -drive "file=$WORK/disk.qcow2,if=virtio,format=qcow2" \
  -drive "file=$WORK/seed.iso,if=virtio,format=raw,readonly=on" \
  -nic "user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:$PORT-:22" \
  -display none -serial "file:$WORK/console.log" &
QEMU_PID=$!

SSH="ssh -i $WORK/id -p $PORT -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 moatly@127.0.0.1"
up=false
for _ in $(seq 1 120); do
  kill -0 "$QEMU_PID" 2>/dev/null || break
  # cloud-init が終わるまで待つ（ユーザーと鍵ができ、パッケージの入れ方が落ち着く）
  if $SSH 'cloud-init status --wait >/dev/null 2>&1; true' 2>/dev/null; then up=true; break; fi
  sleep 2
done
$up || { echo "--- console (last 40 lines)"; tail -n 40 "$WORK/console.log"; die "the VM did not come up"; }
echo "ci-vm: the VM is up"

# リポジトリを送る（.git と bin は送らない）
tar -C "$ROOT" --exclude=./.git --exclude=./bin -cf - . | $SSH 'mkdir -p moatly && tar -C moatly -xf -' \
  || die "could not copy the repository"
IN_VM="${MOATLY_CI_IN_VM_SCRIPT:-scripts/ci-in-vm.sh}"
$SSH "moatly/$IN_VM"
rc=$?
echo "ci-vm: $IN_VM exited with $rc"
# MOATLY_CI_FETCH（VM の中のパス）があれば、電源を切る前に MOATLY_CI_FETCH_TO へ持ち帰る
if [ -n "${MOATLY_CI_FETCH:-}" ]; then
  $SSH "cat $MOATLY_CI_FETCH" > "${MOATLY_CI_FETCH_TO:-./$(basename "$MOATLY_CI_FETCH")}" \
    && echo "ci-vm: fetched $MOATLY_CI_FETCH" || echo "ci-vm: could not fetch $MOATLY_CI_FETCH" >&2
fi
echo "ci-vm: the VM disk grew to $(du -h "$WORK/disk.qcow2" | cut -f1) (in $TMPBASE)"
$SSH 'sudo systemctl poweroff' >/dev/null 2>&1
for _ in $(seq 1 30); do kill -0 "$QEMU_PID" 2>/dev/null || break; sleep 1; done
exit "$rc"
