# Changelog

All notable changes to `storage-explain` are documented in this file.

## [0.6.0] - 2026-12-23

### Added
- `storage-explain all` and `storage-explain all --kubelet` to rank all real host mounts or kubelet pod/CSI volumes by nearest capacity ceiling and active warnings.
- `scripts/capture-fixture.sh` and `scripts/capture-k8s-fixture.sh` for capturing reproducible offline node and cluster fixtures.
- `docs/how-it-works.md` detailing data sources, non-root ceiling math, sysfs tracing, kubelet correlation, deleted-FD deduplication, and `/etc/fstab` drift rules.
- GoReleaser configuration (`.goreleaser.yaml`) and tag-triggered GitHub Actions release workflow for static `linux/amd64` and `linux/arm64` binaries.

## [0.5.0] - 2026-12-18

### Added
- Open-but-deleted space hog scanner (`internal/deletedfds`) reading `/proc/<pid>/fd` + `fdinfo` (and portable `deleted_fds.json` fixtures) with shared-inode deduplication and unreadable-PID counts.
- `/etc/fstab` drift detector (`internal/fstab`) flagging `rw → ro` drift, filesystem type mismatches, missing notable options, and persistent mounts absent from `/etc/fstab`.

## [0.4.0] - 2026-12-16

### Added
- Cluster-side `storage-explain pvc [-n <ns>] <name>` and `storage-explain pv <name>` subcommands via read-only `oc`/`kubectl` JSON queries and offline `<root>/k8s/` fixtures.
- End-to-end resolution of `PVC → PV → StorageClass → VolumeAttachments → mounting Pods` with OpenShift/Kubernetes findings (`Pending`/`Lost`, `Released`, `FileSystemResizePending`, `allowVolumeExpansion=false`, `ReclaimPolicy: Delete`, CSI attach errors, `RWO` multi-node conflicts, and `fsGroup` relabeling notes).

## [0.3.0] - 2026-12-15

### Added
- Node-side Kubernetes and OpenShift kubelet volume detection and `vol_data.json` reader (`internal/kubelet`), correlating CSI `volumeHandle` with Ceph RBD images, OpenStack Cinder VirtIO serials, and OpenShift LVMS/TopoLVM logical volumes.

## [0.2.0] - 2026-12-14

### Added
- Recursive sysfs block stack walker (`internal/blockstack`) tracing `/sys/dev/block`, `/sys/block`, and `/sys/bus/rbd` across LVM, LUKS, multipath, MD RAID, partitions, Ceph RBD, VirtIO/Cinder, NVMe, loop, and SCSI disks, with tree rendering and degraded RAID / read-only device findings.

## [0.1.0] - 2026-12-13

### Added
- Initial read-only, zero-dependency Go CLI (`storage-explain show <path>`) with `/proc/self/mountinfo` parsing, non-root `statfs(2)` block & inode ceilings, `--root` offline fixture harness, table/`--json` renderers, and exit codes `0–4`.
