package model

// ClusterSchemaVersion identifies the JSON output contract for cluster-side
// pvc/pv reports.
const ClusterSchemaVersion = "0.4"

// ClusterReport is the top-level structured output for `storage-explain pvc`
// and `storage-explain pv`.
type ClusterReport struct {
	SchemaVersion string             `json:"schema_version"`
	Kind          string             `json:"kind"` // "pvc" or "pv"
	Target        string             `json:"target"`
	Source        string             `json:"source"` // "oc", "kubectl", or "fixture"
	PVC           *PVCSummary        `json:"pvc,omitempty"`
	PV            *PVSummary         `json:"pv,omitempty"`
	StorageClass  *StorageClassInfo  `json:"storage_class,omitempty"`
	Attachments   []AttachmentInfo   `json:"attachments"`
	Pods          []PodMountInfo     `json:"pods"`
	SourceErrors  []SourceError      `json:"source_errors"`
	Findings      []Finding          `json:"findings"`
	Summary       ClusterSummaryInfo `json:"summary"`
}

// PVCSummary summarizes a Kubernetes/OpenShift PersistentVolumeClaim.
type PVCSummary struct {
	Namespace        string         `json:"namespace"`
	Name             string         `json:"name"`
	UID              string         `json:"uid,omitempty"`
	Phase            string         `json:"phase"`
	VolumeName       string         `json:"volume_name,omitempty"`
	StorageClassName string         `json:"storage_class_name,omitempty"`
	VolumeMode       string         `json:"volume_mode,omitempty"`
	AccessModes      []string       `json:"access_modes"`
	Requested        string         `json:"requested,omitempty"`
	RequestedBytes   *uint64        `json:"requested_bytes,omitempty"`
	Capacity         string         `json:"capacity,omitempty"`
	CapacityBytes    *uint64        `json:"capacity_bytes,omitempty"`
	Conditions       []PVCCondition `json:"conditions,omitempty"`
}

// PVCCondition mirrors status.conditions[] on a PVC (e.g. Resizing, FileSystemResizePending).
type PVCCondition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// PVSummary summarizes a Kubernetes/OpenShift PersistentVolume.
type PVSummary struct {
	Name             string     `json:"name"`
	UID              string     `json:"uid,omitempty"`
	Phase            string     `json:"phase"`
	Reason           string     `json:"reason,omitempty"`
	Message          string     `json:"message,omitempty"`
	Capacity         string     `json:"capacity,omitempty"`
	CapacityBytes    *uint64    `json:"capacity_bytes,omitempty"`
	AccessModes      []string   `json:"access_modes"`
	VolumeMode       string     `json:"volume_mode,omitempty"`
	ReclaimPolicy    string     `json:"reclaim_policy,omitempty"`
	StorageClassName string     `json:"storage_class_name,omitempty"`
	ClaimNamespace   string     `json:"claim_namespace,omitempty"`
	ClaimName        string     `json:"claim_name,omitempty"`
	MountOptions     []string   `json:"mount_options,omitempty"`
	BackendKind      string     `json:"backend_kind,omitempty"` // "csi", "local", "nfs", "hostPath", etc.
	CSI              *PVCSIInfo `json:"csi,omitempty"`
	LocalPath        string     `json:"local_path,omitempty"`
	NFSServer        string     `json:"nfs_server,omitempty"`
	NFSPath          string     `json:"nfs_path,omitempty"`
}

// PVCSIInfo holds CSI driver details from PV.spec.csi.
type PVCSIInfo struct {
	Driver       string `json:"driver"`
	DriverHint   string `json:"driver_hint,omitempty"`
	VolumeHandle string `json:"volume_handle"`
	FSType       string `json:"fs_type,omitempty"`
	ReadOnly     bool   `json:"read_only,omitempty"`
}

// StorageClassInfo summarizes a StorageClass governing a PVC/PV.
type StorageClassInfo struct {
	Name                 string   `json:"name"`
	Provisioner          string   `json:"provisioner"`
	DriverHint           string   `json:"driver_hint,omitempty"`
	ReclaimPolicy        string   `json:"reclaim_policy,omitempty"`
	VolumeBindingMode    string   `json:"volume_binding_mode,omitempty"`
	AllowVolumeExpansion bool     `json:"allow_volume_expansion"`
	MountOptions         []string `json:"mount_options,omitempty"`
}

// AttachmentInfo summarizes a CSI VolumeAttachment for a PV.
type AttachmentInfo struct {
	Name        string `json:"name"`
	Attacher    string `json:"attacher"`
	NodeName    string `json:"node_name"`
	Attached    bool   `json:"attached"`
	AttachError string `json:"attach_error,omitempty"`
	DetachError string `json:"detach_error,omitempty"`
}

// PodMountInfo describes a Pod referencing the target PVC.
type PodMountInfo struct {
	Namespace           string   `json:"namespace"`
	Name                string   `json:"name"`
	UID                 string   `json:"uid,omitempty"`
	Phase               string   `json:"phase,omitempty"`
	NodeName            string   `json:"node_name,omitempty"`
	MountPaths          []string `json:"mount_paths,omitempty"`
	ReadOnly            bool     `json:"read_only,omitempty"`
	FSGroup             *int64   `json:"fs_group,omitempty"`
	FSGroupChangePolicy string   `json:"fs_group_change_policy,omitempty"`
	SELinuxLevel        string   `json:"selinux_level,omitempty"`
}

// SourceError records a non-fatal cluster API/fixture lookup failure.
type SourceError struct {
	Resource string `json:"resource"`
	Error    string `json:"error"`
}

// ClusterSummaryInfo aggregates cluster report counts.
type ClusterSummaryInfo struct {
	Warnings     int  `json:"warnings"`
	Infos        int  `json:"infos"`
	SourceErrors int  `json:"source_errors"`
	HasWarnings  bool `json:"has_warnings"`
}
