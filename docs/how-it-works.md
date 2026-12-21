# How storage-explain Works

`storage-explain` is a read-only, zero-dependency Go CLI. Every number and finding comes directly from Linux kernel interfaces (`/proc`, `/sys`, `statfs(2)`), kubelet metadata (`vol_data.json`), `/etc/fstab`, or read-only `oc`/`kubectl` JSON queries.

---

## 1. Mount Resolution (`/proc/self/mountinfo`)

- On live Linux (`--root` unset), `storage-explain` reads `/proc/self/mountinfo`.
- Under `--root <dir>`, it reads `<root>/proc/self/mountinfo` and falls back to `<root>/proc/1/mountinfo` so `--root /host` works inside containers such as `oc debug node`.
- Paths with kernel octal escapes (such as `\040` for spaces) are decoded per `proc(5)`.
- Target paths are matched by longest path-boundary prefix (`/var/log` matches `/var/log/syslog` and not `/var/logger`). When multiple mounts share the exact same mount point (overmounts), the later entry in `mountinfo` wins.
- Read-only state is true if either per-mount options or superblock options contain `ro`. Combining `ro` with `errors=remount-ro` emits a `warn` finding (`mount.readonly_remount`).

## 2. Capacity Ceilings (`statfs(2)`)

- **Blocks:** Evaluated against the **non-root effective ceiling** (`used / (used + available)`), matching `df(1)`:
  - `used = (blocks - bfree) * block_size`
  - `headroom = bavail * block_size`
  - `reserved = (bfree - bavail) * block_size`
  - Because filesystems like `ext4` reserve 5% for root by default, non-root workloads and container pods hit `ENOSPC` when `bavail == 0` even while `bfree > 0`. Reserved space is shown explicitly in `Notes` and JSON (`reserved`).
- **Inodes:** Evaluated as `(files - ffree) / files`. Filesystems reporting `files == 0` (such as `btrfs`) appear as `unmeasured` rather than `0%`.
- **Byte formatting:** Table output formats bytes as `B` or `KiB`–`EiB` with one decimal, rounded down; `--json` always emits exact integers.
- **Offline mode:** Under `--root <dir>`, `statfs` reads `<root>/statfs.json` if present; otherwise on Linux it calls `statfs(2)` against `<root>/<mountPoint>` (supporting `--root /host`). Missing stats produce a `statfs.source_error` row rather than failing silently.

## 3. Block Device Stack (`/sys/dev/block`, `/sys/block`, `/sys/bus/rbd`)

- Starting from the mount's `major:minor`, `storage-explain` inspects `/sys/dev/block/<major>:<minor>` (or `<root>/sys/dev/block/<major>_<minor>` in portable git fixtures) and walks `slaves/` breadth-first with cycle protection.
- Partitions (`partition` file or `DEVTYPE=partition`) resolve up to their parent whole-disk (`..` in live sysfs or parent disk name in offline fixtures).
- Layer classification:
  - **Device Mapper:** `dm/uuid` prefixes identify `LVM-` (parsing `--`-escaped VG/LV names and thin-pool suffixes), `CRYPT-` (LUKS/dm-crypt), and `mpath-` (multipath).
  - **MD RAID:** reads `md/{level,raid_disks,degraded,sync_action,array_state}` and emits `warn` when `degraded > 0`.
  - **Ceph RBD:** reads `/sys/bus/rbd/devices/<id>/{pool,name,cluster_fsid}`.
  - **Disks:** reads `size` (`sectors * 512`), `ro`, `queue/rotational`, active `queue/scheduler`, `device/{vendor,model}`, and `serial` (including KVM/OpenStack Cinder VirtIO serials).
- Non-block filesystems (`major == 0`) report `status: "not_applicable"`, except multi-device filesystems like `btrfs` whose `/dev/<name>` source can be resolved in `/sys/class/block`.

## 4. Node-Side Kubernetes / OpenShift Correlation (`kubelet`)

- Recognizes kubelet mount paths directly from `mountinfo`:
  - `<kubelet>/pods/<pod-uid>/volumes/kubernetes.io~<plugin>/<vol-name>[/mount]`
  - `<kubelet>/plugins/kubernetes.io/csi/<driver>/<hash>/globalmount`
- For CSI mounts, reads `vol_data.json` beside the mount directory to extract `driverName`, `volumeHandle`, `specVolID`, `nodeName`, `attachmentID`, and `driverMode`. If unreadable, reports `vol_data_read: false` with the exact error.
- Correlates `volumeHandle` against the traced `block_stack`:
  - **Ceph RBD (ODF / Ceph-CSI):** matches `/sys/bus/rbd/devices/<id>/name` (`csi-vol-<uuid>`) against the UUID suffix of `volumeHandle`.
  - **OpenStack Cinder CSI:** matches VirtIO `/sys/block/vd*/serial` (first 20 chars of the Cinder volume UUID) as a prefix of `volumeHandle`.
  - **OpenShift LVMS / TopoLVM:** matches the LVM logical volume name against `volumeHandle` or `pv_name`.

## 5. Open-Deleted Space Hogs (`/proc/<pid>/fd` + `fdinfo`)

- Scans `/proc/<pid>/fd/*` for symlinks ending in ` (deleted)` pointing to regular files (`S_IFREG`).
- Matches files against the target mount by `(major, minor)` from `stat(2)` on the FD or `mnt_id` from `/proc/<pid>/fdinfo/<fd>` — catching container processes even when their container mount namespace paths differ from the host path.
- Deduplicates shared open FDs pointing to the same `(major, minor, inode)` so reclaimed-on-close bytes are not double-counted across worker processes.
- Counts permission-denied PIDs in `unreadable_pids` instead of assuming zero.
- Escalates held space to `warn` when ≥ 100 MiB, ≥ 5% of total filesystem size, or when the `blocks` ceiling is already in `warn`.

## 6. `/etc/fstab` Drift

- Compares live `mountinfo` options and filesystem type against `/etc/fstab` (skipping kubelet-managed mounts and virtual kernel filesystems unless explicitly listed).
- Flags `rw → ro` drift (`warn`), `fs_type` mismatches (`warn`), missing notable options (`noexec`, `nosuid`, `nodev`, `noatime`, `nodiratime`, `sync`, `dirsync`), and persistent mounts absent from `/etc/fstab` (`info`).

## 7. Cluster-Side `pvc` & `pv` Inspection

- Executes read-only `oc get ... -o json` (falling back to `kubectl`) with a 15-second timeout, or loads captured JSON under `--root <dir>/k8s/`.
- Resolves `PVC → PV → StorageClass → VolumeAttachments → mounting Pods`. Non-fatal RBAC or missing-object failures are recorded in `source_errors` rather than aborting the report.

## 8. Offline Fixtures & Golden Tests

- Host fixtures live in `internal/cli/testdata/hosts/`, node triage fixtures in `internal/cli/testdata/all/`, and cluster fixtures in `internal/cli/testdata/cluster/`.
- Capture real snapshots with `scripts/capture-fixture.sh` or `scripts/capture-k8s-fixture.sh`, place them in `testdata/`, and regenerate goldens with:
  ```sh
  go test ./internal/cli -run 'Test(Hosts|Cluster|All)Fixtures' -update
  ```
