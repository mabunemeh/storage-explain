#!/bin/sh
# Capture a read-only offline host fixture for storage-explain golden tests.
#
# Usage:
#   sudo sh scripts/capture-fixture.sh <target-path> <out-dir> [--root /host]
#
# After capturing, copy <out-dir> into internal/cli/testdata/hosts/<case> and run:
#   go test ./internal/cli -run TestHostsFixtures -update

set -eu

if [ "$#" -lt 2 ]; then
  echo "Usage: sh scripts/capture-fixture.sh <target-path> <out-dir> [--root /host]" >&2
  exit 2
fi

TARGET="$1"
OUT="$2"
HOST_ROOT=""
if [ "${3:-}" = "--root" ] && [ -n "${4:-}" ]; then
  HOST_ROOT="${4%/}"
fi

MOUNTINFO="$HOST_ROOT/proc/self/mountinfo"
if [ ! -r "$MOUNTINFO" ] && [ -r "$HOST_ROOT/proc/1/mountinfo" ]; then
  MOUNTINFO="$HOST_ROOT/proc/1/mountinfo"
fi

if [ ! -r "$MOUNTINFO" ]; then
  echo "error: cannot read mountinfo at $MOUNTINFO" >&2
  exit 1
fi

mkdir -p "$OUT/proc/self" "$OUT/etc" "$OUT/sys/dev/block" "$OUT/sys/block"
printf '%s\n' "$TARGET" > "$OUT/target.txt"
cp "$MOUNTINFO" "$OUT/proc/self/mountinfo"

if [ -r "$HOST_ROOT/etc/fstab" ]; then
  cp "$HOST_ROOT/etc/fstab" "$OUT/etc/fstab"
fi

# Resolve the target path's mount point and statfs numbers using stat(1).
REAL_TARGET="$HOST_ROOT$TARGET"
if [ ! -e "$REAL_TARGET" ]; then
  echo "warning: $REAL_TARGET does not exist; statfs.json will be empty" >&2
  printf '{}\n' > "$OUT/statfs.json"
else
  MOUNT_PT=$(df -P "$REAL_TARGET" | awk 'NR==2 {print $6}')
  # Strip HOST_ROOT prefix if inspecting /host.
  if [ -n "$HOST_ROOT" ]; then
    MOUNT_PT="${MOUNT_PT#"$HOST_ROOT"}"
    [ -z "$MOUNT_PT" ] && MOUNT_PT="/"
  fi

  BSIZE=$(stat -f -c '%S' "$REAL_TARGET")
  BLOCKS=$(stat -f -c '%b' "$REAL_TARGET")
  BFREE=$(stat -f -c '%f' "$REAL_TARGET")
  BAVAIL=$(stat -f -c '%a' "$REAL_TARGET")
  FILES=$(stat -f -c '%c' "$REAL_TARGET")
  FFREE=$(stat -f -c '%d' "$REAL_TARGET")

  cat > "$OUT/statfs.json" <<EOF
{
  "$MOUNT_PT": {
    "block_size": $BSIZE,
    "blocks": $BLOCKS,
    "bfree": $BFREE,
    "bavail": $BAVAIL,
    "files": $FILES,
    "ffree": $FFREE
  }
}
EOF

  # Copy kubelet vol_data.json if target sits inside a kubelet CSI mount.
  VOL_DIR=$(dirname "$MOUNT_PT")
  if [ -r "$HOST_ROOT$VOL_DIR/vol_data.json" ]; then
    mkdir -p "$OUT$VOL_DIR"
    cp "$HOST_ROOT$VOL_DIR/vol_data.json" "$OUT$VOL_DIR/vol_data.json"
  fi
fi

copy_sys_file() {
  src="$1"
  dst="$2"
  if [ -r "$src" ]; then
    mkdir -p "$(dirname "$dst")"
    cp "$src" "$dst" 2>/dev/null || true
  fi
}

copy_block_dir() {
  src_dir="$1"
  dst_dir="$2"
  mkdir -p "$dst_dir"
  for rel in uevent dev size ro partition serial \
             queue/rotational queue/scheduler \
             device/model device/vendor device/serial \
             dm/name dm/uuid \
             md/level md/raid_disks md/degraded md/sync_action md/array_state \
             loop/backing_file; do
    copy_sys_file "$src_dir/$rel" "$dst_dir/$rel"
  done
  if [ -d "$src_dir/slaves" ]; then
    mkdir -p "$dst_dir/slaves"
    for s in "$src_dir/slaves"/*; do
      [ -e "$s" ] || continue
      sname=$(basename "$s")
      # Track slave link as a portable regular file for clean git checkouts.
      : > "$dst_dir/slaves/$sname"
      if [ -d "$HOST_ROOT/sys/class/block/$sname" ] && [ ! -d "$OUT/sys/block/$sname" ]; then
        copy_block_dir "$HOST_ROOT/sys/class/block/$sname" "$OUT/sys/block/$sname"
      fi
    done
  fi
}

# Capture sysfs for the target mount's major:minor (saved with portable major_minor dir name).
if [ -n "${MOUNT_PT:-}" ]; then
  MAJMIN=$(awk -v mp="$MOUNT_PT" '$5 == mp {dev=$3} END {print dev}' "$OUT/proc/self/mountinfo")
  if [ -n "$MAJMIN" ] && [ -d "$HOST_ROOT/sys/dev/block/$MAJMIN" ]; then
    PORTABLE=$(printf '%s' "$MAJMIN" | tr ':' '_')
    copy_block_dir "$HOST_ROOT/sys/dev/block/$MAJMIN" "$OUT/sys/dev/block/$PORTABLE"
  fi
fi

# Capture Ceph RBD sysfs metadata if present.
if [ -d "$HOST_ROOT/sys/bus/rbd/devices" ]; then
  for r in "$HOST_ROOT/sys/bus/rbd/devices"/*; do
    [ -d "$r" ] || continue
    rid=$(basename "$r")
    for f in pool name cluster_fsid; do
      copy_sys_file "$r/$f" "$OUT/sys/bus/rbd/devices/$rid/$f"
    done
  done
fi

echo "Captured host fixture in $OUT"
echo "Next: copy to internal/cli/testdata/hosts/<case> and run:"
echo "  go test ./internal/cli -run TestHostsFixtures -update"
