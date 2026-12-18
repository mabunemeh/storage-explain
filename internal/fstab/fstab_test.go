package fstab

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mabunemeh/storage-explain/internal/mountinfo"
)

func TestInspectRWToROAndOptionDrift(t *testing.T) {
	root := t.TempDir()
	content := `# comment line
UUID=1111 / ext4 defaults,errors=remount-ro 0 1
/dev/sdb1 /srv/data ext4 defaults,noexec,nosuid,errors=remount-ro 0 2
/dev/sdc1 /mnt/my\040share xfs ro,noatime 0 0
UUID=swap none swap sw 0 0
`
	p := filepath.Join(root, "etc", "fstab")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write fstab: %v", err)
	}

	// Case 1: configured rw+noexec+nosuid, live is ro without noexec
	m1 := mountinfo.Entry{
		MountPoint:   "/srv/data",
		FSType:       "ext4",
		MountOptions: []string{"ro", "relatime", "nosuid"},
		SuperOptions: []string{"ro", "errors=remount-ro"},
	}
	got1 := Inspect(root, m1, false)
	if got1.Status != "matched" || got1.ConfiguredRO || !got1.LiveRO {
		t.Fatalf("unexpected fstab result: %+v", got1)
	}
	if len(got1.Drift) != 2 {
		t.Fatalf("expected 2 drift items (rw->ro and missing noexec), got %+v", got1.Drift)
	}

	// Case 2: escaped space mount point configured ro, live is rw
	m2 := mountinfo.Entry{
		MountPoint:   "/mnt/my share",
		FSType:       "xfs",
		MountOptions: []string{"rw", "noatime"},
	}
	got2 := Inspect(root, m2, false)
	if got2.Status != "matched" || !got2.ConfiguredRO || got2.LiveRO {
		t.Fatalf("unexpected escaped-space result: %+v", got2)
	}
	if len(got2.Drift) != 1 || !strings.Contains(got2.Drift[0], "configured ro") {
		t.Fatalf("unexpected drift: %+v", got2.Drift)
	}

	// Case 3: absent persistent mount
	m3 := mountinfo.Entry{
		MountPoint:   "/mnt/manual",
		FSType:       "ext4",
		MountOptions: []string{"rw"},
	}
	got3 := Inspect(root, m3, false)
	if got3.Status != "absent" {
		t.Fatalf("status = %q, want absent", got3.Status)
	}

	// Case 4: kubelet mount is not_applicable
	got4 := Inspect(root, m3, true)
	if got4.Status != "not_applicable" {
		t.Fatalf("status = %q, want not_applicable", got4.Status)
	}

	// Case 5: tmpfs absent from fstab is not_applicable
	m5 := mountinfo.Entry{MountPoint: "/run", FSType: "tmpfs", MountOptions: []string{"rw"}}
	got5 := Inspect(root, m5, false)
	if got5.Status != "not_applicable" {
		t.Fatalf("status = %q, want not_applicable", got5.Status)
	}
}
