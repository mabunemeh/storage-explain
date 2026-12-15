package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mabunemeh/storage-explain/internal/model"
)

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		in   uint64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{1024 * 1024 * 1024, "1.0 GiB"},
		{10*1024*1024*1024 - 1, "9.9 GiB"},
	}
	for _, tc := range tests {
		if got := FormatBytes(tc.in); got != tc.want {
			t.Errorf("FormatBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTableAndJSON(t *testing.T) {
	lim := uint64(10 * 1024 * 1024 * 1024)
	use := uint64(9 * 1024 * 1024 * 1024)
	head := uint64(512 * 1024 * 1024)
	pct := 94.74
	nearest := "blocks"

	rep := model.Report{
		SchemaVersion: model.SchemaVersion,
		Target:        "/var/lib/data",
		WarnPercent:   85,
		Mount: model.MountInfo{
			MountID:      12,
			ParentID:     1,
			Major:        253,
			Minor:        16,
			Root:         "/",
			MountPoint:   "/var/lib/data",
			FSType:       "ext4",
			Source:       "/dev/vdb",
			MountOptions: []string{"rw"},
			SuperOptions: []string{"rw"},
		},
		Ceilings: []model.Ceiling{
			{
				Key:         "blocks",
				Name:        "blocks",
				Source:      "statfs",
				Limit:       &lim,
				Usage:       &use,
				Headroom:    &head,
				UsedPercent: &pct,
				Unit:        "bytes",
				Status:      model.StatusWarn,
				Notes:       "512.0 MiB reserved for root (non-root ceiling)",
			},
		},
		Findings: []model.Finding{
			{
				Code:     "ceiling.warn",
				Severity: model.SeverityWarn,
				Message:  "blocks usage 94.7% is at or above warn threshold 85%",
			},
		},
		Summary: model.Summary{
			Nearest:     &nearest,
			Total:       1,
			Warned:      1,
			HasWarnings: true,
		},
	}

	var buf bytes.Buffer
	if err := Table(&buf, rep, TableOptions{MaxWidth: 80}); err != nil {
		t.Fatalf("Table failed: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"nearest ceiling: blocks 94.7%",
		"mount:  /var/lib/data (ext4, /dev/vdb, rw, 253:16)",
		"notes truncated to fit 80 columns",
		"[warn] blocks usage 94.7%",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q:\n%s", want, out)
		}
	}

	var jbuf bytes.Buffer
	if err := JSON(&jbuf, rep); err != nil {
		t.Fatalf("JSON failed: %v", err)
	}
	var roundTrip model.Report
	if err := json.Unmarshal(jbuf.Bytes(), &roundTrip); err != nil {
		t.Fatalf("JSON output invalid: %v", err)
	}
	if roundTrip.SchemaVersion != model.SchemaVersion || roundTrip.Ceilings[0].Limit == nil || *roundTrip.Ceilings[0].Limit != lim {
		t.Fatalf("unexpected JSON round-trip: %+v", roundTrip)
	}
}

func TestRenderBlockStackTree(t *testing.T) {
	size := uint64(100 * 1024 * 1024 * 1024)
	rot := true
	deg := 1
	rep := model.Report{
		SchemaVersion: model.SchemaVersion,
		Target:        "/srv/pg",
		WarnPercent:   85,
		Mount: model.MountInfo{
			MountPoint: "/srv/pg",
			FSType:     "xfs",
			Source:     "/dev/mapper/vgdata-pg",
			Major:      253,
			Minor:      1,
		},
		BlockStack: &model.BlockStack{
			Status:     model.BlockStackOK,
			RootDevice: "dm-1",
			Devices: []model.BlockDevice{
				{
					Name:      "dm-1",
					Kind:      "lvm",
					SizeBytes: &size,
					DM:        &model.DMInfo{Name: "vgdata-pg", VG: "vgdata", LV: "pg"},
					Slaves:    []string{"md0"},
				},
				{
					Name:      "md0",
					Kind:      "mdraid",
					SizeBytes: &size,
					MD:        &model.MDInfo{Level: "raid1", Degraded: &deg, SyncAction: "recover"},
					Slaves:    []string{"sda1", "sdb1"},
				},
				{Name: "sda1", Kind: "partition", SizeBytes: &size, Slaves: []string{"sda"}},
				{Name: "sdb1", Kind: "partition", SizeBytes: &size, Slaves: []string{"sdb"}},
				{Name: "sda", Kind: "disk", SizeBytes: &size, Model: "QEMU HARDDISK", Rotational: &rot},
				{Name: "sdb", Kind: "disk", SizeBytes: &size, Model: "QEMU HARDDISK", Rotational: &rot},
			},
		},
	}

	var buf bytes.Buffer
	if err := Table(&buf, rep, TableOptions{Wide: true}); err != nil {
		t.Fatalf("Table failed: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"block stack:",
		"dm-1 (lvm, 100.0 GiB, vgdata/pg)",
		"└─ md0 (mdraid, 100.0 GiB, raid1, degraded=1, sync=recover)",
		"├─ sda1 (partition, 100.0 GiB)",
		"│  └─ sda (disk, 100.0 GiB, QEMU HARDDISK, HDD)",
		"└─ sdb1 (partition, 100.0 GiB)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderKubernetesSection(t *testing.T) {
	rep := model.Report{
		SchemaVersion: model.SchemaVersion,
		Target:        "/var/lib/kubelet/pods/pod-1/volumes/kubernetes.io~csi/pvc-1/mount/data",
		WarnPercent:   85,
		Mount: model.MountInfo{
			MountPoint: "/var/lib/kubelet/pods/pod-1/volumes/kubernetes.io~csi/pvc-1/mount",
			FSType:     "ext4",
			Source:     "/dev/vdb",
			Major:      253,
			Minor:      16,
		},
		Kubernetes: &model.KubernetesInfo{
			Scope:         "pod_volume",
			VolumePlugin:  "csi",
			PodUID:        "pod-1",
			PVName:        "pvc-1",
			CSIDriver:     "cinder.csi.openstack.org",
			DriverHint:    "OpenStack Cinder CSI",
			VolumeHandle:  "9f2c8a10-4b3e-41d2-8a01-1234567890ab",
			DriverMode:    "persistent",
			VolDataRead:   true,
			MatchedDevice: "vdb",
			MatchReason:   "virtio/disk serial prefix matches volume_handle",
		},
	}

	var buf bytes.Buffer
	if err := Table(&buf, rep, TableOptions{Wide: true}); err != nil {
		t.Fatalf("Table failed: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"kubernetes:",
		"scope:   pod_volume (csi)",
		"pod uid: pod-1",
		"pv:      pvc-1",
		"driver:  cinder.csi.openstack.org (OpenStack Cinder CSI)",
		"device:  vdb (virtio/disk serial prefix matches volume_handle)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q:\n%s", want, out)
		}
	}
}
