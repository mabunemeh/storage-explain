package kubelet

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mabunemeh/storage-explain/internal/model"
)

func TestInspectNonKubeletReturnsNil(t *testing.T) {
	got := Inspect(t.TempDir(), "/var/lib/pgsql", "xfs", model.BlockStack{})
	if got != nil {
		t.Fatalf("expected nil for non-kubelet mount, got %+v", got)
	}
}

func TestInspectODFRBDCorrelation(t *testing.T) {
	root := t.TempDir()
	mp := "/var/lib/kubelet/pods/4f2c9a1e-8b10-4a91-b3d2-0a1234567890/volumes/kubernetes.io~csi/pvc-8a3f1120/mount"
	volDataFile := filepath.Join(root, "var/lib/kubelet/pods/4f2c9a1e-8b10-4a91-b3d2-0a1234567890/volumes/kubernetes.io~csi/pvc-8a3f1120/vol_data.json")
	writeFile(t, volDataFile, `{
  "specVolID": "pvc-8a3f1120",
  "volumeHandle": "0001-0011-openshift-storage-0000000000000001-8a3f1120-5e1c-4c09-a2d8-112233445566",
  "driverName": "openshift-storage.rbd.csi.ceph.com",
  "nodeName": "worker-0",
  "attachmentID": "csi-abc123",
  "driverMode": "persistent"
}`)

	bs := model.BlockStack{
		Status:     model.BlockStackOK,
		RootDevice: "rbd0",
		Devices: []model.BlockDevice{
			{
				Name: "rbd0",
				Kind: "rbd",
				RBD: &model.RBDInfo{
					Pool:  "ocs-storagecluster-cephblockpool",
					Image: "csi-vol-8a3f1120-5e1c-4c09-a2d8-112233445566",
				},
			},
		},
	}

	got := Inspect(root, mp, "xfs", bs)
	if got == nil {
		t.Fatal("expected KubernetesInfo, got nil")
	}
	if !got.VolDataRead || got.VolDataError != "" {
		t.Fatalf("expected vol_data.json read cleanly, got %+v", got)
	}
	if got.CSIDriver != "openshift-storage.rbd.csi.ceph.com" || got.DriverHint != "Ceph RBD / OpenShift ODF" {
		t.Fatalf("unexpected driver fields: %+v", got)
	}
	if got.MatchedDevice != "rbd0" || got.MatchReason != "rbd image UUID matches volume_handle" {
		t.Fatalf("unexpected correlation: %+v", got)
	}
}

func TestInspectCinderSerialPrefixCorrelation(t *testing.T) {
	root := t.TempDir()
	mp := "/var/lib/kubelet/pods/1111-2222/volumes/kubernetes.io~csi/pvc-cinder-01/mount"
	volDataFile := filepath.Join(root, "var/lib/kubelet/pods/1111-2222/volumes/kubernetes.io~csi/pvc-cinder-01/vol_data.json")
	writeFile(t, volDataFile, `{
  "specVolID": "pvc-cinder-01",
  "volumeHandle": "9f2c8a10-4b3e-41d2-8a01-1234567890ab",
  "driverName": "cinder.csi.openstack.org",
  "driverMode": "persistent"
}`)

	bs := model.BlockStack{
		Status:     model.BlockStackOK,
		RootDevice: "vdb",
		Devices: []model.BlockDevice{
			{
				Name:   "vdb",
				Kind:   "virtio",
				Serial: "9f2c8a10-4b3e-41d2-8",
			},
		},
	}

	got := Inspect(root, mp, "ext4", bs)
	if got == nil {
		t.Fatal("expected KubernetesInfo, got nil")
	}
	if got.DriverHint != "OpenStack Cinder CSI" {
		t.Fatalf("DriverHint = %q, want OpenStack Cinder CSI", got.DriverHint)
	}
	if got.MatchedDevice != "vdb" {
		t.Fatalf("MatchedDevice = %q, want vdb", got.MatchedDevice)
	}
}

func TestInspectLVMSCorrelation(t *testing.T) {
	root := t.TempDir()
	mp := "/var/lib/kubelet/pods/aaaa-bbbb/volumes/kubernetes.io~csi/pvc-lvms-01/mount"
	volDataFile := filepath.Join(root, "var/lib/kubelet/pods/aaaa-bbbb/volumes/kubernetes.io~csi/pvc-lvms-01/vol_data.json")
	writeFile(t, volDataFile, `{
  "specVolID": "pvc-lvms-01",
  "volumeHandle": "6b2e91f0-7c12-4c91-9e11-deadbeef0001",
  "driverName": "topolvm.io",
  "driverMode": "persistent"
}`)

	bs := model.BlockStack{
		Status:     model.BlockStackOK,
		RootDevice: "dm-0",
		Devices: []model.BlockDevice{
			{
				Name: "dm-0",
				Kind: "lvm",
				DM: &model.DMInfo{
					Name: "vg1-6b2e91f0--7c12--4c91--9e11--deadbeef0001",
					VG:   "vg1",
					LV:   "6b2e91f0-7c12-4c91-9e11-deadbeef0001",
				},
			},
		},
	}

	got := Inspect(root, mp, "xfs", bs)
	if got == nil || got.MatchedDevice != "dm-0" || got.DriverHint != "OpenShift LVMS / TopoLVM" {
		t.Fatalf("unexpected LVMS inspection: %+v", got)
	}
}

func TestInspectMissingVolDataReportedHonestly(t *testing.T) {
	mp := "/var/lib/kubelet/pods/pod-uid-1/volumes/kubernetes.io~csi/pvc-missing-vd/mount"
	got := Inspect(t.TempDir(), mp, "ext4", model.BlockStack{})
	if got == nil {
		t.Fatal("expected KubernetesInfo even without vol_data.json")
	}
	if got.VolDataRead || got.VolDataError == "" {
		t.Fatalf("expected VolDataRead=false with VolDataError, got %+v", got)
	}
	if got.PodUID != "pod-uid-1" || got.PVName != "pvc-missing-vd" {
		t.Fatalf("expected path-derived metadata preserved, got %+v", got)
	}
}

func TestInspectGlobalmountAndEmptyDir(t *testing.T) {
	gm := "/var/lib/kubelet/plugins/kubernetes.io/csi/openshift-storage.rbd.csi.ceph.com/9b7f3e/globalmount"
	gotGM := Inspect(t.TempDir(), gm, "xfs", model.BlockStack{})
	if gotGM == nil || gotGM.Scope != "csi_globalmount" || gotGM.CSIDriver != "openshift-storage.rbd.csi.ceph.com" {
		t.Fatalf("unexpected globalmount result: %+v", gotGM)
	}

	ed := "/var/lib/kubelet/pods/pod-uid-2/volumes/kubernetes.io~empty-dir/cache-vol"
	gotED := Inspect(t.TempDir(), ed, "tmpfs", model.BlockStack{})
	if gotED == nil || gotED.VolumePlugin != "empty-dir" || gotED.Medium != "memory" || gotED.VolumeName != "cache-vol" {
		t.Fatalf("unexpected emptyDir result: %+v", gotED)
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
