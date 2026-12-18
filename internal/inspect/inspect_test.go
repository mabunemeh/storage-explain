package inspect

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mabunemeh/storage-explain/internal/model"
)

func TestRunInodeCeilingWins(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "proc/self/mountinfo"),
		"29 1 253:16 / /var/lib/app rw,relatime - ext4 /dev/vdb rw,errors=remount-ro\n")
	writeFile(t, filepath.Join(root, "statfs.json"), `{
  "/var/lib/app": {
    "block_size": 4096,
    "blocks": 2621440,
    "bfree": 2097152,
    "bavail": 1966080,
    "files": 100000,
    "ffree": 4000
  }
}`)

	rep, err := Run(Options{Target: "/var/lib/app/data", Root: root, WarnPercent: 85})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if rep.Summary.Nearest == nil || *rep.Summary.Nearest != "inodes" {
		t.Fatalf("expected nearest ceiling 'inodes', got %v", rep.Summary.Nearest)
	}
	if !rep.Summary.HasWarnings || rep.Summary.Warned != 1 {
		t.Fatalf("expected 1 warning, got summary %+v", rep.Summary)
	}
	if rep.Ceilings[0].Key != "inodes" || rep.Ceilings[0].Status != model.StatusWarn {
		t.Fatalf("expected first ceiling to be warned inodes, got %+v", rep.Ceilings[0])
	}
	if rep.Ceilings[1].Key != "blocks" || rep.Ceilings[1].Reserved == nil {
		t.Fatalf("expected second ceiling to be blocks with root-reserved bytes, got %+v", rep.Ceilings[1])
	}
}

func TestRunReadOnlyRemountWarning(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "proc/self/mountinfo"),
		"29 1 8:1 / /data ro,relatime - ext4 /dev/sda1 ro,errors=remount-ro\n")
	writeFile(t, filepath.Join(root, "statfs.json"), `{
  "/data": {
    "block_size": 4096,
    "blocks": 100000,
    "bfree": 80000,
    "bavail": 75000,
    "files": 50000,
    "ffree": 49000
  }
}`)

	rep, err := Run(Options{Target: "/data", Root: root, WarnPercent: 85})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if !rep.Mount.ReadOnly {
		t.Fatalf("expected Mount.ReadOnly = true")
	}
	if !rep.Summary.HasWarnings {
		t.Fatalf("expected HasWarnings = true for ro + errors=remount-ro")
	}
	found := false
	for _, f := range rep.Findings {
		if f.Code == "mount.readonly_remount" && f.Severity == model.SeverityWarn {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected mount.readonly_remount warn finding, got %+v", rep.Findings)
	}
}

func TestRunPartialReportOnStatfsError(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "proc/self/mountinfo"),
		"29 1 8:1 / /data rw,relatime - xfs /dev/sda1 rw\n")
	// statfs.json intentionally omits /data
	writeFile(t, filepath.Join(root, "statfs.json"), `{}`)

	rep, err := Run(Options{Target: "/data/sub", Root: root, WarnPercent: 85})
	if err != nil {
		t.Fatalf("expected partial report, got error: %v", err)
	}
	if len(rep.Ceilings) != 1 || rep.Ceilings[0].Status != model.StatusSourceError {
		t.Fatalf("expected single source_error ceiling, got %+v", rep.Ceilings)
	}
	if rep.Summary.NotMeasured != 1 {
		t.Fatalf("expected NotMeasured=1, got %d", rep.Summary.NotMeasured)
	}
}

func TestRunZeroInodesUnmeasured(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "proc/self/mountinfo"),
		"29 1 0:42 / /mnt/btrfs rw,relatime - btrfs /dev/nvme0n1p3 rw\n")
	writeFile(t, filepath.Join(root, "statfs.json"), `{
  "/mnt/btrfs": {
    "block_size": 4096,
    "blocks": 100000,
    "bfree": 50000,
    "bavail": 50000,
    "files": 0,
    "ffree": 0
  }
}`)

	rep, err := Run(Options{Target: "/mnt/btrfs", Root: root, WarnPercent: 85})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if rep.Summary.NotMeasured != 1 {
		t.Fatalf("expected NotMeasured=1 for zero-inode FS, got %d", rep.Summary.NotMeasured)
	}
	if rep.Ceilings[0].Key != "blocks" || rep.Ceilings[1].Key != "inodes" || rep.Ceilings[1].Status != model.StatusUnmeasured {
		t.Fatalf("unexpected ceiling order/status: %+v", rep.Ceilings)
	}
}

func TestRunDegradedMDRaidAndReadOnlyDeviceFindings(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "proc/self/mountinfo"),
		"29 1 9:0 / /srv/raid rw,relatime - ext4 /dev/md0 rw\n")
	writeFile(t, filepath.Join(root, "statfs.json"), `{
  "/srv/raid": {
    "block_size": 4096,
    "blocks": 100000,
    "bfree": 80000,
    "bavail": 75000,
    "files": 50000,
    "ffree": 49000
  }
}`)
	writeFile(t, filepath.Join(root, "sys/dev/block/9:0/uevent"), "MAJOR=9\nMINOR=0\nDEVNAME=md0\nDEVTYPE=disk\n")
	writeFile(t, filepath.Join(root, "sys/dev/block/9:0/dev"), "9:0\n")
	writeFile(t, filepath.Join(root, "sys/dev/block/9:0/size"), "204800\n")
	writeFile(t, filepath.Join(root, "sys/dev/block/9:0/ro"), "1\n")
	writeFile(t, filepath.Join(root, "sys/dev/block/9:0/md/level"), "raid1\n")
	writeFile(t, filepath.Join(root, "sys/dev/block/9:0/md/degraded"), "1\n")
	writeFile(t, filepath.Join(root, "sys/dev/block/9:0/md/sync_action"), "recover\n")

	rep, err := Run(Options{Target: "/srv/raid", Root: root, WarnPercent: 85})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if rep.BlockStack == nil || rep.BlockStack.Status != model.BlockStackOK {
		t.Fatalf("expected BlockStack ok, got %+v", rep.BlockStack)
	}
	if !rep.Summary.HasWarnings {
		t.Fatalf("expected HasWarnings=true for degraded RAID and ro=1 device")
	}

	codes := map[string]model.Severity{}
	for _, f := range rep.Findings {
		codes[f.Code] = f.Severity
	}
	if codes["block.mdraid_degraded"] != model.SeverityWarn {
		t.Errorf("expected block.mdraid_degraded warn, got %+v", rep.Findings)
	}
	if codes["block.mdraid_sync"] != model.SeverityInfo {
		t.Errorf("expected block.mdraid_sync info, got %+v", rep.Findings)
	}
	if codes["block.device_readonly"] != model.SeverityWarn {
		t.Errorf("expected block.device_readonly warn, got %+v", rep.Findings)
	}
}

func TestRunKubeletEmptyDirMemoryFinding(t *testing.T) {
	root := t.TempDir()
	mp := "/var/lib/kubelet/pods/9999-aaaa/volumes/kubernetes.io~empty-dir/scratch"
	writeFile(t, filepath.Join(root, "proc/self/mountinfo"),
		"44 29 0:51 / "+mp+" rw,relatime - tmpfs tmpfs rw,size=1048576k\n")
	writeFile(t, filepath.Join(root, "statfs.json"), `{
  "`+mp+`": {
    "block_size": 4096,
    "blocks": 262144,
    "bfree": 200000,
    "bavail": 200000,
    "files": 100000,
    "ffree": 99500
  }
}`)

	rep, err := Run(Options{Target: mp + "/tmpfile", Root: root, WarnPercent: 85})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if rep.Kubernetes == nil || rep.Kubernetes.Medium != "memory" || rep.Kubernetes.VolumeName != "scratch" {
		t.Fatalf("unexpected KubernetesInfo: %+v", rep.Kubernetes)
	}
	found := false
	for _, f := range rep.Findings {
		if f.Code == "k8s.emptydir_memory" && f.Severity == model.SeverityInfo {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected k8s.emptydir_memory info finding, got %+v", rep.Findings)
	}
}

func TestRunDeletedFDsAndFstabDriftFindings(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "proc/self/mountinfo"),
		"64 29 253:16 / /srv/pg ro,relatime - ext4 /dev/vdb ro,errors=remount-ro\n")
	writeFile(t, filepath.Join(root, "statfs.json"), `{
  "/srv/pg": {
    "block_size": 4096,
    "blocks": 2621440,
    "bfree": 1310720,
    "bavail": 1179648,
    "files": 655360,
    "ffree": 600000
  }
}`)
	writeFile(t, filepath.Join(root, "etc/fstab"), "/dev/vdb /srv/pg ext4 defaults,noexec,errors=remount-ro 0 2\n")
	writeFile(t, filepath.Join(root, "deleted_fds.json"), `{
  "unreadable_pids": 2,
  "files": [
    {"pid": 4200, "comm": "postgres", "path": "/srv/pg/wal/0001 (deleted)", "size_bytes": 536870912, "major": 253, "minor": 16, "mnt_id": 64, "ino": 101}
  ]
}`)

	rep, err := Run(Options{Target: "/srv/pg/data", Root: root, WarnPercent: 85})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if rep.DeletedFDs == nil || rep.DeletedFDs.TotalBytes != 536870912 {
		t.Fatalf("unexpected DeletedFDs: %+v", rep.DeletedFDs)
	}
	if rep.Fstab == nil || rep.Fstab.Status != "matched" || len(rep.Fstab.Drift) != 2 {
		t.Fatalf("unexpected Fstab: %+v", rep.Fstab)
	}

	codes := map[string]model.Severity{}
	for _, f := range rep.Findings {
		codes[f.Code] = f.Severity
	}
	if codes["deleted_fds.space_held"] != model.SeverityWarn {
		t.Errorf("expected deleted_fds.space_held warn, got %+v", rep.Findings)
	}
	if codes["fstab.rw_to_ro_drift"] != model.SeverityWarn {
		t.Errorf("expected fstab.rw_to_ro_drift warn, got %+v", rep.Findings)
	}
	if codes["fstab.option_drift"] != model.SeverityInfo {
		t.Errorf("expected fstab.option_drift info, got %+v", rep.Findings)
	}
}

func TestRunNothingReportable(t *testing.T) {
	root := t.TempDir()
	_, err := Run(Options{Target: "/anything", Root: root, WarnPercent: 85})
	if !errors.Is(err, ErrNothingReportable) {
		t.Fatalf("expected ErrNothingReportable, got %v", err)
	}
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}
