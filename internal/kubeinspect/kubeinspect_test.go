package kubeinspect

import (
	"context"
	"errors"
	"testing"

	"github.com/mabunemeh/storage-explain/internal/inspect"
	"github.com/mabunemeh/storage-explain/internal/kubeclient"
	"github.com/mabunemeh/storage-explain/internal/model"
)

type fakeClient struct {
	pvcs map[string]kubeclient.PVC
	pvs  map[string]kubeclient.PV
	scs  map[string]kubeclient.StorageClass
	atts []kubeclient.VolumeAttachment
	pods []kubeclient.Pod

	scErr  error
	attErr error
}

func (f *fakeClient) Source() string { return "fixture" }

func (f *fakeClient) GetPVC(_ context.Context, ns, name string) (kubeclient.PVC, error) {
	if p, ok := f.pvcs[ns+"/"+name]; ok {
		return p, nil
	}
	return kubeclient.PVC{}, kubeclient.ErrNotFound
}

func (f *fakeClient) GetPV(_ context.Context, name string) (kubeclient.PV, error) {
	if p, ok := f.pvs[name]; ok {
		return p, nil
	}
	return kubeclient.PV{}, kubeclient.ErrNotFound
}

func (f *fakeClient) GetStorageClass(_ context.Context, name string) (kubeclient.StorageClass, error) {
	if f.scErr != nil {
		return kubeclient.StorageClass{}, f.scErr
	}
	if sc, ok := f.scs[name]; ok {
		return sc, nil
	}
	return kubeclient.StorageClass{}, kubeclient.ErrNotFound
}

func (f *fakeClient) ListVolumeAttachments(_ context.Context) ([]kubeclient.VolumeAttachment, error) {
	if f.attErr != nil {
		return nil, f.attErr
	}
	return f.atts, nil
}

func (f *fakeClient) ListPods(_ context.Context, _ string) ([]kubeclient.Pod, error) {
	return f.pods, nil
}

func TestInspectPVCFullChainAndFindings(t *testing.T) {
	scName := "standard-cinder"
	allowExp := false
	fsg := int64(1000)

	c := &fakeClient{
		pvcs: map[string]kubeclient.PVC{
			"apps/mysql-data": {
				Metadata: kubeclient.ObjectMeta{Name: "mysql-data", Namespace: "apps"},
				Spec: kubeclient.PVCSpec{
					VolumeName:       "pvc-001",
					StorageClassName: &scName,
					AccessModes:      []string{"ReadWriteOnce"},
					VolumeMode:       "Filesystem",
					Resources:        kubeclient.PVCResources{Requests: map[string]string{"storage": "100Gi"}},
				},
				Status: kubeclient.PVCStatus{
					Phase:    "Bound",
					Capacity: map[string]string{"storage": "50Gi"},
					Conditions: []kubeclient.PVCCondition{
						{Type: "FileSystemResizePending", Status: "True"},
					},
				},
			},
		},
		pvs: map[string]kubeclient.PV{
			"pvc-001": {
				Metadata: kubeclient.ObjectMeta{Name: "pvc-001"},
				Spec: kubeclient.PVSpec{
					Capacity:                      map[string]string{"storage": "50Gi"},
					AccessModes:                   []string{"ReadWriteOnce"},
					PersistentVolumeReclaimPolicy: "Delete",
					StorageClassName:              scName,
					CSI: &kubeclient.CSIVolumeSource{
						Driver:       "cinder.csi.openstack.org",
						VolumeHandle: "9f2c8a10-4b3e-41d2-8a01-1234567890ab",
						FSType:       "ext4",
					},
				},
				Status: kubeclient.PVStatus{Phase: "Bound"},
			},
		},
		scs: map[string]kubeclient.StorageClass{
			scName: {
				Metadata:             kubeclient.ObjectMeta{Name: scName},
				Provisioner:          "cinder.csi.openstack.org",
				ReclaimPolicy:        "Delete",
				VolumeBindingMode:    "WaitForFirstConsumer",
				AllowVolumeExpansion: &allowExp,
			},
		},
		atts: []kubeclient.VolumeAttachment{
			{
				Metadata: kubeclient.ObjectMeta{Name: "csi-att-1"},
				Spec: kubeclient.VolumeAttachmentSpec{
					Attacher: "cinder.csi.openstack.org",
					NodeName: "worker-2",
					Source:   kubeclient.VolumeAttachmentSource{PersistentVolumeName: "pvc-001"},
				},
				Status: kubeclient.VolumeAttachmentStatus{
					Attached:    false,
					AttachError: &kubeclient.VolumeError{Message: "Multi-Attach error"},
				},
			},
		},
		pods: []kubeclient.Pod{
			{
				Metadata: kubeclient.ObjectMeta{Name: "mysql-0", Namespace: "apps"},
				Spec: kubeclient.PodSpec{
					NodeName:        "worker-1",
					SecurityContext: &kubeclient.PodSecurityContext{FSGroup: &fsg},
					Volumes:         []kubeclient.PodVolume{{Name: "data", PersistentVolumeClaim: &kubeclient.PVCVolumeMount{ClaimName: "mysql-data"}}},
					Containers:      []kubeclient.PodContainer{{Name: "mysql", VolumeMounts: []kubeclient.VolumeMount{{Name: "data", MountPath: "/var/lib/mysql"}}}},
				},
				Status: kubeclient.PodStatus{Phase: "Running"},
			},
			{
				Metadata: kubeclient.ObjectMeta{Name: "mysql-1", Namespace: "apps"},
				Spec: kubeclient.PodSpec{
					NodeName:   "worker-2",
					Volumes:    []kubeclient.PodVolume{{Name: "data", PersistentVolumeClaim: &kubeclient.PVCVolumeMount{ClaimName: "mysql-data"}}},
					Containers: []kubeclient.PodContainer{{Name: "mysql", VolumeMounts: []kubeclient.VolumeMount{{Name: "data", MountPath: "/var/lib/mysql"}}}},
				},
				Status: kubeclient.PodStatus{Phase: "Pending"},
			},
		},
	}

	rep, err := InspectPVC(context.Background(), c, "apps", "mysql-data")
	if err != nil {
		t.Fatalf("InspectPVC failed: %v", err)
	}
	if !rep.Summary.HasWarnings {
		t.Fatalf("expected warnings, got summary %+v", rep.Summary)
	}

	codes := map[string]model.Severity{}
	for _, f := range rep.Findings {
		codes[f.Code] = f.Severity
	}
	for _, want := range []struct {
		code string
		sev  model.Severity
	}{
		{"k8s.resize_pending", model.SeverityWarn},
		{"k8s.expansion_disabled", model.SeverityWarn},
		{"k8s.attachment_error", model.SeverityWarn},
		{"k8s.multi_attach_rwo", model.SeverityWarn},
		{"k8s.reclaim_delete", model.SeverityInfo},
		{"k8s.openshift_fsgroup_relabel", model.SeverityInfo},
	} {
		if codes[want.code] != want.sev {
			t.Errorf("finding %q = %q, want %q (all: %+v)", want.code, codes[want.code], want.sev, rep.Findings)
		}
	}
}

func TestInspectPVPartialSourceErrorsAndReleasedPhase(t *testing.T) {
	c := &fakeClient{
		pvs: map[string]kubeclient.PV{
			"pvc-old": {
				Metadata: kubeclient.ObjectMeta{Name: "pvc-old"},
				Spec: kubeclient.PVSpec{
					StorageClassName:              "ocs-rbd",
					PersistentVolumeReclaimPolicy: "Retain",
					ClaimRef:                      &kubeclient.ClaimRef{Namespace: "legacy", Name: "old-claim"},
				},
				Status: kubeclient.PVStatus{Phase: "Released"},
			},
		},
		scErr:  errors.New("forbidden: cannot get storageclasses"),
		attErr: errors.New("forbidden: cannot list volumeattachments"),
	}

	rep, err := InspectPV(context.Background(), c, "pvc-old")
	if err != nil {
		t.Fatalf("InspectPV failed: %v", err)
	}
	if rep.Summary.SourceErrors != 3 {
		t.Fatalf("expected 3 source errors (pvc, storageclass, volumeattachments), got %+v", rep.SourceErrors)
	}
	if !rep.Summary.HasWarnings {
		t.Fatalf("expected HasWarnings=true for Released PV")
	}
}

func TestInspectMissingPrimaryReturnsNothingReportable(t *testing.T) {
	c := &fakeClient{}
	if _, err := InspectPVC(context.Background(), c, "default", "nope"); !errors.Is(err, inspect.ErrNothingReportable) {
		t.Fatalf("expected ErrNothingReportable, got %v", err)
	}
	if _, err := InspectPV(context.Background(), c, "nope"); !errors.Is(err, inspect.ErrNothingReportable) {
		t.Fatalf("expected ErrNothingReportable, got %v", err)
	}
}
