package mountinfo

import (
	"strings"
	"testing"
)

const sampleMountinfo = `
22 29 0:20 / /sys rw,nosuid,nodev,noexec,relatime shared:7 - sysfs sysfs rw
29 1 259:2 / / rw,relatime shared:1 - ext4 /dev/nvme0n1p2 rw,errors=remount-ro
64 29 253:0 / /var rw,relatime shared:30 - xfs /dev/mapper/vg0-var rw,attr2,inode64
65 64 253:1 / /var/lib/kubelet/pods/a1b2/volumes/kubernetes.io~csi/pvc-1234/mount rw,relatime shared:45 - ext4 /dev/vdb rw
66 29 8:16 / /mnt/my\040data ro,relatime - ext4 /dev/sdb1 ro,errors=remount-ro
70 29 8:32 / /data rw,relatime - ext4 /dev/sdc1 rw
71 70 8:48 / /data rw,relatime - xfs /dev/sdd1 rw
`

func TestParseAndResolve(t *testing.T) {
	entries, err := Parse(strings.NewReader(sampleMountinfo))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(entries) != 7 {
		t.Fatalf("expected 7 entries, got %d", len(entries))
	}

	tests := []struct {
		name      string
		target    string
		wantMP    string
		wantFS    string
		wantRO    bool
		wantFound bool
	}{
		{
			name:      "root fallback",
			target:    "/etc/hosts",
			wantMP:    "/",
			wantFS:    "ext4",
			wantRO:    false,
			wantFound: true,
		},
		{
			name:      "prefix boundary respected",
			target:    "/varnish/cache",
			wantMP:    "/",
			wantFS:    "ext4",
			wantRO:    false,
			wantFound: true,
		},
		{
			name:      "nested kubelet CSI mount wins over /var",
			target:    "/var/lib/kubelet/pods/a1b2/volumes/kubernetes.io~csi/pvc-1234/mount/pgdata/base",
			wantMP:    "/var/lib/kubelet/pods/a1b2/volumes/kubernetes.io~csi/pvc-1234/mount",
			wantFS:    "ext4",
			wantRO:    false,
			wantFound: true,
		},
		{
			name:      "octal escaped space in mount point",
			target:    "/mnt/my data/file.txt",
			wantMP:    "/mnt/my data",
			wantFS:    "ext4",
			wantRO:    true,
			wantFound: true,
		},
		{
			name:      "later overmount shadows earlier mount at same mount point",
			target:    "/data/app",
			wantMP:    "/data",
			wantFS:    "xfs",
			wantRO:    false,
			wantFound: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ResolvePath(entries, tc.target)
			if ok != tc.wantFound {
				t.Fatalf("ResolvePath(%q) found=%v, want %v", tc.target, ok, tc.wantFound)
			}
			if !ok {
				return
			}
			if got.MountPoint != tc.wantMP {
				t.Errorf("MountPoint = %q, want %q", got.MountPoint, tc.wantMP)
			}
			if got.FSType != tc.wantFS {
				t.Errorf("FSType = %q, want %q", got.FSType, tc.wantFS)
			}
			if got.IsReadOnly() != tc.wantRO {
				t.Errorf("IsReadOnly() = %v, want %v", got.IsReadOnly(), tc.wantRO)
			}
		})
	}
}

func TestParseLineErrors(t *testing.T) {
	badLines := []string{
		"not enough fields",
		"1 2 3:4 / /mnt rw - ext4",
		"abc 2 3:4 / /mnt rw - ext4 /dev/sda1 rw",
		"1 2 baddev / /mnt rw - ext4 /dev/sda1 rw",
	}
	for _, line := range badLines {
		if _, err := ParseLine(line); err == nil {
			t.Errorf("expected error for malformed line %q, got nil", line)
		}
	}
}

func TestUnescapeOctal(t *testing.T) {
	got := unescapeOctal(`/mnt/hello\040world\134sub\011tab`)
	want := "/mnt/hello world\\sub\ttab"
	if got != want {
		t.Errorf("unescapeOctal = %q, want %q", got, want)
	}
}
