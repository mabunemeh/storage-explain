# storage-explain

Show what storage stack backs a Linux or Kubernetes/OpenShift path, which capacity ceiling (blocks or inodes) you will hit first, and what hidden constraint is biting it.

Read-only, zero external Go dependencies, and offline-testable via `--root` fixture trees.

## Install

```sh
go install github.com/mabunemeh/storage-explain/cmd/storage-explain@latest
```

Requires Go 1.25 or newer. Static `linux/amd64` and `linux/arm64` binaries, with a `checksums.txt`, are attached to each [release](https://github.com/mabunemeh/storage-explain/releases).

## Usage

```sh
storage-explain show /var/lib/app              # host mount, ceilings, block stack
storage-explain show /var/lib/app --json       # machine-readable, exact integers
storage-explain show /var/lib/app --warn 90    # custom warning threshold (default 85)
storage-explain show /var/lib/app --wide       # show notes without terminal truncation
storage-explain show /var --root /host         # inspect host root (e.g. inside oc debug node)

storage-explain all                            # rank all real mounts on a host
storage-explain all --kubelet --root /host     # triage all kubelet pod/CSI mounts on a node

storage-explain pvc -n prod data-db-0          # cluster PVC -> PV -> StorageClass -> Pods
storage-explain pv pvc-8a3f1120                # cluster PV -> PVC -> StorageClass -> Pods
storage-explain pvc -n prod data-db-0 --json   # machine-readable cluster report
```

Example output:

```text
storage-explain
nearest ceiling: blocks 40.0% (40.0 GiB of 100.0 GiB)
target: /var/lib/pgsql/data
mount:  /var/lib/pgsql (xfs, /dev/mapper/vg--data-pg--vol, rw, 253:1)

Name    Source  Limit      Usage     Headroom  Used   Unit    Status  Notes
blocks  statfs  100.0 GiB  40.0 GiB  60.0 GiB  40.0%  bytes   ok
inodes  statfs  52428800   428800    52000000  0.8%   inodes  ok

block stack:
  dm-1 (lvm, 100.0 GiB, vg-data/pg-vol)
  └─ dm-0 (luks, 100.0 GiB, crypt_data)
     └─ md0 (mdraid, 100.0 GiB, raid1, degraded=1, sync=recover)
        ├─ sda1 (partition, 100.0 GiB)
        │  └─ sda (disk, 100.0 GiB, QEMU HARDDISK, HDD)
        └─ sdb1 (partition, 100.0 GiB)
           └─ sdb (disk, 100.0 GiB, QEMU HARDDISK, HDD)

findings:
  [warn] MD RAID device md0 (raid1) is degraded (1 missing disk(s))
  [info] MD RAID device md0 sync_action is recover
```

### What it inspects

- **Blocks** are evaluated against the **non-root effective ceiling** (`used / (used + available)`), matching `df(1)` so root-reserved blocks (e.g. ext4's default 5%) do not mask an impending `ENOSPC` for non-root workloads and pods. Reserved space is called out explicitly in `Notes` and JSON (`reserved`).
- **Inodes** are measured from `statfs(2)` (`files` / `ffree`). Filesystems that do not report total inodes (such as btrfs) appear as `unmeasured` instead of a misleading `0%`.
- **Block device stack** traces `/sys/dev/block/<major>:<minor>` down through `slaves/` and partition parents: Device Mapper (`LVM` VG/LV, `dm-crypt`/LUKS, `multipath`), MD RAID (`level`, `degraded`, `sync_action`), Ceph RBD (`/sys/bus/rbd/devices`), VirtIO/Cinder serials, NVMe, loop, and SCSI disks.
- **Node-side Kubernetes / OpenShift correlation** detects kubelet volume layouts (`kubernetes.io~csi`, `empty-dir`, `local-volume`, CSI `globalmount`), reads `vol_data.json` (including under `--root /host` inside `oc debug node`), identifies CSI drivers (OpenShift ODF Ceph RBD/CephFS, OpenStack Cinder CSI, OpenShift LVMS/TopoLVM, etc.), and correlates `volumeHandle` with the underlying RBD image, VirtIO serial, or LVM logical volume.
- **Open-but-deleted space hogs** scans `/proc/<pid>/fd` + `fdinfo` (or `<root>/deleted_fds.json` in fixtures) for unlinked regular files still holding space on the target mount's device or mount ID (including container PIDs), deduplicates shared inodes, groups usage by PID/comm, and reports unreadable PIDs honestly.
- **`/etc/fstab` drift** compares live mount options and filesystem type against `/etc/fstab` (skipping kubelet-managed and virtual mounts), flagging `rw → ro` drift, filesystem type mismatches, missing notable options, and persistent mounts absent from `/etc/fstab`.
- **Cluster-side `pvc` & `pv` inspection** queries `oc` (auto-falling back to `kubectl`, read-only `-o json`) or offline JSON fixtures under `--root <dir>/k8s/` to resolve `PVC → PV → StorageClass → VolumeAttachments → mounting Pods`, surfacing `Pending`/`Lost`/`Released` phases, `FileSystemResizePending`, `allowVolumeExpansion: false`, `ReclaimPolicy: Delete`, CSI attachment errors, `ReadWriteOnce` multi-node pod conflicts, and OpenShift `fsGroup`/SELinux relabeling notes.
- **Findings** flag ceilings at/above `--warn`, read-only remounts (`ro` with `errors=remount-ro`), degraded MD RAID arrays, read-only underlying block devices (`ro=1`), held deleted-FD space, `rw → ro` fstab drift, and memory-backed `emptyDir` / ephemeral CSI volumes.
- **Node-wide triage (`all` / `all --kubelet`)** ranks all real mounts (or kubelet pod/CSI volumes, deduplicating CSI `globalmount` staging entries) nearest-ceiling first with warning summaries.
- **Partial reporting:** If a data source fails (e.g. `statfs` or `/sys/dev/block` unavailable), `storage-explain` emits an explicit `source_error` rather than silently omitting it.

See [docs/how-it-works.md](docs/how-it-works.md) for data sources, non-root ceiling math, sysfs tracing, kubelet correlation, and fixture capture details.

### Exit codes

- `0` — report produced and no warnings triggered.
- `1` — report produced and a measured ceiling is at or above `--warn`, or a warning-severity finding is present.
- `2` — usage error.
- `3` — nothing could be reported (target path missing, `mountinfo` unreadable, or no mount matched). Nothing is written to stdout.
- `4` — output write error (takes precedence over `1`).

## Development

```sh
go test -race ./...                                                  # unit + offline fixtures
go test ./internal/cli -run 'Test(Hosts|Cluster|All)Fixtures' -update # regenerate golden outputs
go vet ./...
```

Capture real-host or cluster fixtures with `scripts/capture-fixture.sh` and `scripts/capture-k8s-fixture.sh`.

## License

Apache-2.0.
