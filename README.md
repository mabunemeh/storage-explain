# storage-explain

Show what storage stack backs a Linux or Kubernetes/OpenShift path, which capacity ceiling (blocks or inodes) you will hit first, and what hidden constraint is biting it.

Read-only, zero external Go dependencies, and offline-testable via `--root` fixture trees.

## Install

```sh
go install github.com/mabunemeh/storage-explain/cmd/storage-explain@latest
```

Requires Go 1.25 or newer.

## Usage

```sh
storage-explain show /var/lib/app              # human-readable table
storage-explain show /var/lib/app --json       # machine-readable, exact integers
storage-explain show /var/lib/app --warn 90    # custom warning threshold (default 85)
storage-explain show /var/lib/app --wide       # show notes without terminal truncation
storage-explain show /var --root /host         # inspect host root (e.g. inside oc debug node)
```

Example output:

```text
storage-explain
nearest ceiling: inodes 96.0% (96000 of 100000)
target: /var/lib/app/cache
mount:  /var/lib/app (ext4, /dev/vdb, rw, 253:16)

Name    Source  Limit     Usage    Headroom  Used   Unit    Status  Notes
inodes  statfs  100000    96000    4000      96.0%  inodes  warn
blocks  statfs  10.0 GiB  2.0 GiB  7.5 GiB   21.1%  bytes   ok      512.0 MiB reserved for root (non-root ceiling)

findings:
  [warn] inodes usage 96.0% is at or above warn threshold 85%
```

### How ceilings are measured

- **Blocks** are evaluated against the **non-root effective ceiling** (`used / (used + available)`), matching `df(1)` so root-reserved blocks (e.g. ext4's default 5%) do not mask an impending `ENOSPC` for non-root workloads and pods. Reserved space is called out explicitly in `Notes` and JSON (`reserved`).
- **Inodes** are measured from `statfs(2)` (`files` / `ffree`). Filesystems that do not report total inodes (such as btrfs) appear as `unmeasured` instead of a misleading `0%`.
- **Read-only remounts** (`ro` combined with `errors=remount-ro`) emit a `warn` finding and exit `1`, even when space usage is low.
- **Partial reporting:** If a data source fails (e.g. `statfs` unavailable), `storage-explain` emits a `<source>.source_error` row rather than silently omitting it.

### Exit codes

- `0` — report produced and no warnings triggered.
- `1` — report produced and a measured ceiling is at or above `--warn`, or a warning-severity finding is present.
- `2` — usage error.
- `3` — nothing could be reported (target path missing, `mountinfo` unreadable, or no mount matched). Nothing is written to stdout.
- `4` — output write error (takes precedence over `1`).

## Roadmap

Built incrementally from Linux host fundamentals up through OpenShift/Kubernetes storage. See [docs/roadmap.md](docs/roadmap.md) for the planned v0.2–v0.6 milestones (block stack tracing, kubelet CSI `vol_data.json` correlation, `pvc`/`pv` subcommands via `oc`/`kubectl`, open-deleted FDs, and `/etc/fstab` drift).

## Development

```sh
go test -race ./...                                  # unit + offline fixture tests
go test ./internal/cli -run TestHostsFixtures -update # regenerate golden fixture outputs
go vet ./...
```

## License

Apache-2.0.
