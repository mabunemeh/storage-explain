package kubeclient

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestParseQuantity(t *testing.T) {
	tests := []struct {
		in   string
		want uint64
		ok   bool
	}{
		{"50Gi", 50 * 1024 * 1024 * 1024, true},
		{"500Mi", 500 * 1024 * 1024, true},
		{"1Ti", 1024 * 1024 * 1024 * 1024, true},
		{"10G", 10_000_000_000, true},
		{"1.5Gi", 1610612736, true},
		{"4096", 4096, true},
		{"", 0, false},
		{"50ZZ", 0, false},
		{"-10Gi", 0, false},
	}
	for _, tc := range tests {
		got, ok := ParseQuantity(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseQuantity(%q) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestFixtureClient(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, filepath.Join(root, "k8s/pvcs/prod/data-0.json"), `{
  "metadata": {"name": "data-0", "namespace": "prod"},
  "spec": {"volumeName": "pvc-123"},
  "status": {"phase": "Bound"}
}`)
	writeFixture(t, filepath.Join(root, "k8s/pvs/pvc-123.json"), `{
  "metadata": {"name": "pvc-123"},
  "spec": {"storageClassName": "ocs-rbd"},
  "status": {"phase": "Bound"}
}`)
	writeFixture(t, filepath.Join(root, "k8s/storageclasses/ocs-rbd.json"), `{
  "metadata": {"name": "ocs-rbd"},
  "provisioner": "openshift-storage.rbd.csi.ceph.com",
  "allowVolumeExpansion": true
}`)
	writeFixture(t, filepath.Join(root, "k8s/volumeattachments.json"), `{
  "items": [{"metadata": {"name": "csi-att-1"}, "spec": {"nodeName": "worker-0", "source": {"persistentVolumeName": "pvc-123"}}, "status": {"attached": true}}]
}`)
	writeFixture(t, filepath.Join(root, "k8s/pods/prod.json"), `{
  "items": [{"metadata": {"name": "db-0", "namespace": "prod"}, "spec": {"nodeName": "worker-0"}}]
}`)

	c, err := New(Options{Root: root})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	if c.Source() != "fixture" {
		t.Fatalf("Source() = %q, want fixture", c.Source())
	}

	ctx := context.Background()
	pvc, err := c.GetPVC(ctx, "prod", "data-0")
	if err != nil || pvc.Spec.VolumeName != "pvc-123" {
		t.Fatalf("GetPVC = (%+v, %v)", pvc, err)
	}
	pv, err := c.GetPV(ctx, "pvc-123")
	if err != nil || pv.Spec.StorageClassName != "ocs-rbd" {
		t.Fatalf("GetPV = (%+v, %v)", pv, err)
	}
	sc, err := c.GetStorageClass(ctx, "ocs-rbd")
	if err != nil || sc.AllowVolumeExpansion == nil || !*sc.AllowVolumeExpansion {
		t.Fatalf("GetStorageClass = (%+v, %v)", sc, err)
	}
	atts, err := c.ListVolumeAttachments(ctx)
	if err != nil || len(atts) != 1 {
		t.Fatalf("ListVolumeAttachments = (%+v, %v)", atts, err)
	}
	pods, err := c.ListPods(ctx, "prod")
	if err != nil || len(pods) != 1 {
		t.Fatalf("ListPods = (%+v, %v)", pods, err)
	}

	if _, err := c.GetPVC(ctx, "prod", "does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing PVC, got %v", err)
	}
}

func writeFixture(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}
