# storage-explain Roadmap

`storage-explain` is structured in small, independent milestones that preserve a zero-dependency Go stdlib core and offline `--root` testability at every step.

## v0.1 — Mount resolution & capacity ceilings (current)
- `storage-explain show <path>` with `--root`, `--warn`, `--json`, `--wide`, and exit codes `0–4`.
- `/proc/self/mountinfo` (and `/proc/1/mountinfo` fallback under `--root /host`) parsing with octal unescaping, overmount handling, and longest-prefix path resolution.
- `statfs(2)` block (non-root effective ceiling + root-reserved note) and inode ceilings ranked nearest-first.
- Findings for ceiling warnings and `ro` + `errors=remount-ro` remounts.
- Offline fixture harness in `internal/cli/testdata/hosts/`.

## v0.2 — Block device stack (`/sys/dev/block` & `/sys/block`)
- Walk `slaves/` recursively from the mount's `major:minor` down to the physical/virtual disk.
- Recognize partitions, Device Mapper (`LVM` / LVMS / TopoLVM, `dm-crypt`/LUKS, `multipath`, thin-pool), MD RAID (`degraded` / resync state), and underlying block devices (VirtIO/Cinder, NVMe, SCSI, Ceph `rbd`).
- Extend JSON report with top-level `block_stack`.

## v0.3 — Node-side Kubernetes / OpenShift volume correlation
- Detect kubelet mount layouts (`/var/lib/kubelet/pods/<uid>/volumes/kubernetes.io~csi/<pv>/mount`, `empty-dir`, `local-volume`, CSI `globalmount`) directly from `mountinfo`.
- Parse kubelet `vol_data.json` under `--root` (works offline and inside `oc debug node` with `--root /host`).
- Surface Pod UID, PV name, CSI driver (e.g. `openshift-storage.rbd.csi.ceph.com`, `cinder.csi.openstack.org`, `topolvm.io`), and `volumeHandle`, correlating with the underlying RBD/Cinder/LV device.
- Extend JSON report with top-level `kubernetes`.

## v0.4 — Cluster-side `pvc` & `pv` subcommands
- `storage-explain pvc [-n <ns>] <name>` and `storage-explain pv <name>`.
- Read-only `oc` / `kubectl` JSON queries (auto-detected, no `client-go` dependency) with offline fixture JSON support under `--root`.
- Resolve `PVC → PV → StorageClass → VolumeAttachment → mounting Pods`.
- Flag `Pending`/`Lost` phases, `allowVolumeExpansion: false`, `FileSystemResizePending`, `reclaimPolicy: Delete`, detached `VolumeAttachment`, and OpenShift SELinux/storage notes.

## v0.5 — Open-but-deleted space hogs & `/etc/fstab` drift
- Scan `/proc/<pid>/fd` for `(deleted)` files on the target mount, summing bytes held per PID/comm and honestly reporting unreadable PIDs.
- Compare live mount options against `/etc/fstab` to catch runtime `rw → ro` drift and mounts missing from `/etc/fstab`.

## v0.6 — Host/node-wide ranking & fixture capture scripts
- `storage-explain all` to rank all host mounts (or `--kubelet` for PV mounts only) by nearest ceiling.
- `scripts/capture-fixture.sh` for capturing real Linux / OpenShift node snapshots into `testdata/hosts/`.
