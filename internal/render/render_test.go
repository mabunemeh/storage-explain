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

func TestRenderClusterTableAndJSON(t *testing.T) {
	rep := model.ClusterReport{
		SchemaVersion: model.ClusterSchemaVersion,
		Kind:          "pvc",
		Target:        "prod/data-db-0",
		Source:        "fixture",
		PVC: &model.PVCSummary{
			Namespace:   "prod",
			Name:        "data-db-0",
			Phase:       "Bound",
			Requested:   "100Gi",
			Capacity:    "50Gi",
			AccessModes: []string{"ReadWriteOnce"},
			VolumeMode:  "Filesystem",
		},
		PV: &model.PVSummary{
			Name:          "pvc-8a3f",
			Phase:         "Bound",
			Capacity:      "50Gi",
			ReclaimPolicy: "Delete",
			BackendKind:   "csi",
			CSI: &model.PVCSIInfo{
				Driver:       "openshift-storage.rbd.csi.ceph.com",
				DriverHint:   "Ceph RBD / OpenShift ODF",
				VolumeHandle: "0001-0011-8a3f",
				FSType:       "xfs",
			},
		},
		StorageClass: &model.StorageClassInfo{
			Name:                 "ocs-storagecluster-ceph-rbd",
			AllowVolumeExpansion: true,
			VolumeBindingMode:    "Immediate",
			ReclaimPolicy:        "Delete",
		},
		Attachments: []model.AttachmentInfo{
			{Name: "csi-att-1", NodeName: "worker-0", Attached: true, Attacher: "openshift-storage.rbd.csi.ceph.com"},
		},
		Pods: []model.PodMountInfo{
			{Namespace: "prod", Name: "db-0", Phase: "Running", NodeName: "worker-0", MountPaths: []string{"/var/lib/pgsql"}},
		},
		SourceErrors: []model.SourceError{},
		Findings: []model.Finding{
			{Code: "k8s.resize_pending", Severity: model.SeverityWarn, Message: "PVC condition FileSystemResizePending is True"},
		},
		Summary: model.ClusterSummaryInfo{Warnings: 1, HasWarnings: true},
	}

	var buf bytes.Buffer
	if err := ClusterTable(&buf, rep); err != nil {
		t.Fatalf("ClusterTable failed: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"storage-explain pvc",
		"status: warn (1 warning)",
		"pvc:          prod/data-db-0 (Bound, requested 100Gi, capacity 50Gi, RWO, Filesystem)",
		"csi:          openshift-storage.rbd.csi.ceph.com (Ceph RBD / OpenShift ODF)",
		"storageclass: ocs-storagecluster-ceph-rbd (expandable: yes, binding: Immediate, reclaim: Delete)",
		"prod/db-0 (Running, node=worker-0) -> /var/lib/pgsql (rw)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("cluster table missing %q:\n%s", want, out)
		}
	}

	var jbuf bytes.Buffer
	if err := ClusterJSON(&jbuf, rep); err != nil {
		t.Fatalf("ClusterJSON failed: %v", err)
	}
	var rt model.ClusterReport
	if err := json.Unmarshal(jbuf.Bytes(), &rt); err != nil {
		t.Fatalf("invalid cluster JSON: %v", err)
	}
	if rt.Target != "prod/data-db-0" || !rt.Summary.HasWarnings {
		t.Fatalf("unexpected cluster JSON round-trip: %+v", rt)
	}
}

func TestRenderDeletedFDsAndFstab(t *testing.T) {
	rep := model.Report{
		SchemaVersion: model.SchemaVersion,
		Target:        "/srv/pg",
		WarnPercent:   85,
		Mount: model.MountInfo{
			MountPoint: "/srv/pg",
			FSType:     "ext4",
			Source:     "/dev/vdb",
			Major:      253,
			Minor:      16,
			ReadOnly:   true,
		},
		DeletedFDs: &model.DeletedFDsInfo{
			Status:         "ok",
			TotalFiles:     2,
			TotalBytes:     4 * 1024 * 1024 * 1024,
			UnreadablePIDs: 3,
			Processes: []model.DeletedFDProcess{
				{PID: 18422, Comm: "postgres", FileCount: 2, Bytes: 4 * 1024 * 1024 * 1024, Sample: "/srv/pg/pg_wal/0001"},
			},
		},
		Fstab: &model.FstabInfo{
			Status:       "matched",
			Source:       "/dev/vdb",
			FSType:       "ext4",
			Options:      []string{"defaults", "errors=remount-ro"},
			ConfiguredRO: false,
			LiveRO:       true,
			Drift:        []string{"configured rw in /etc/fstab, currently mounted ro"},
		},
	}

	var buf bytes.Buffer
	if err := Table(&buf, rep, TableOptions{Wide: true}); err != nil {
		t.Fatalf("Table failed: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"deleted open files:",
		"total: 4.0 GiB across 2 files (3 processes unreadable)",
		"pid 18422 (postgres)  2 files  4.0 GiB  /srv/pg/pg_wal/0001",
		"fstab:",
		"drift: configured rw in /etc/fstab, currently mounted ro",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q:\n%s", want, out)
		}
	}
}
