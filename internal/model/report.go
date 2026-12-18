package model

// SchemaVersion identifies the JSON output contract for storage-explain.
const SchemaVersion = "0.5"

// Status describes the evaluation state of a single ceiling reading.
type Status string

const (
	StatusOK          Status = "ok"
	StatusWarn        Status = "warn"
	StatusUnmeasured  Status = "unmeasured"
	StatusSourceError Status = "source_error"
)

// BlockStackStatus describes whether the block device stack was resolved.
type BlockStackStatus string

const (
	BlockStackOK            BlockStackStatus = "ok"
	BlockStackNotApplicable BlockStackStatus = "not_applicable"
	BlockStackSourceError   BlockStackStatus = "source_error"
)

// Severity classifies a diagnostic finding.
type Severity string

const (
	SeverityInfo Severity = "info"
	SeverityWarn Severity = "warn"
)

// Report is the top-level structured output for a storage-explain inspection.
// Fields are ordered intentionally for readable JSON output and extensible
// across future milestones (Kubernetes/OpenShift, deleted FDs, fstab).
type Report struct {
	SchemaVersion string          `json:"schema_version"`
	Target        string          `json:"target"`
	WarnPercent   int             `json:"warn_percent"`
	Mount         MountInfo       `json:"mount"`
	Kubernetes    *KubernetesInfo `json:"kubernetes,omitempty"`
	BlockStack    *BlockStack     `json:"block_stack,omitempty"`
	DeletedFDs    *DeletedFDsInfo `json:"deleted_fds,omitempty"`
	Fstab         *FstabInfo      `json:"fstab,omitempty"`
	Ceilings      []Ceiling       `json:"ceilings"`
	Findings      []Finding       `json:"findings"`
	Summary       Summary         `json:"summary"`
}

// MountInfo describes the resolved Linux mount backing the target path.
type MountInfo struct {
	MountID      int      `json:"mount_id"`
	ParentID     int      `json:"parent_id"`
	Major        int      `json:"major"`
	Minor        int      `json:"minor"`
	Root         string   `json:"root"`
	MountPoint   string   `json:"mount_point"`
	FSType       string   `json:"fs_type"`
	Source       string   `json:"source"`
	MountOptions []string `json:"mount_options"`
	SuperOptions []string `json:"super_options"`
	ReadOnly     bool     `json:"read_only"`
}

// KubernetesInfo describes node-side Kubernetes or OpenShift volume metadata
// inferred from kubelet mount layouts and vol_data.json, correlated with the
// underlying block stack when possible.
type KubernetesInfo struct {
	Scope         string `json:"scope"`
	VolumePlugin  string `json:"volume_plugin"`
	PodUID        string `json:"pod_uid,omitempty"`
	VolumeName    string `json:"volume_name,omitempty"`
	PVName        string `json:"pv_name,omitempty"`
	CSIDriver     string `json:"csi_driver,omitempty"`
	DriverHint    string `json:"driver_hint,omitempty"`
	VolumeHandle  string `json:"volume_handle,omitempty"`
	DriverMode    string `json:"driver_mode,omitempty"`
	NodeName      string `json:"node_name,omitempty"`
	AttachmentID  string `json:"attachment_id,omitempty"`
	Medium        string `json:"medium,omitempty"`
	VolDataRead   bool   `json:"vol_data_read"`
	VolDataError  string `json:"vol_data_error,omitempty"`
	MatchedDevice string `json:"matched_device,omitempty"`
	MatchReason   string `json:"match_reason,omitempty"`
}

// BlockStack holds the traced Linux block device hierarchy under a mount.
type BlockStack struct {
	Status     BlockStackStatus `json:"status"`
	Reason     string           `json:"reason,omitempty"`
	RootDevice string           `json:"root_device,omitempty"`
	Devices    []BlockDevice    `json:"devices,omitempty"`
}

// BlockDevice describes one layer in the Linux block stack (DM/LVM/LUKS/multipath,
// MD RAID, partition, Ceph RBD, VirtIO, NVMe, loop, or SCSI disk).
type BlockDevice struct {
	Name        string   `json:"name"`
	Major       int      `json:"major"`
	Minor       int      `json:"minor"`
	Kind        string   `json:"kind"`
	SizeBytes   *uint64  `json:"size_bytes,omitempty"`
	ReadOnly    bool     `json:"read_only"`
	Rotational  *bool    `json:"rotational,omitempty"`
	Scheduler   string   `json:"scheduler,omitempty"`
	Vendor      string   `json:"vendor,omitempty"`
	Model       string   `json:"model,omitempty"`
	Serial      string   `json:"serial,omitempty"`
	DM          *DMInfo  `json:"dm,omitempty"`
	MD          *MDInfo  `json:"md,omitempty"`
	RBD         *RBDInfo `json:"rbd,omitempty"`
	BackingFile string   `json:"backing_file,omitempty"`
	Slaves      []string `json:"slaves,omitempty"`
}

// DMInfo describes a Linux Device Mapper layer (LVM, dm-crypt/LUKS, multipath).
type DMInfo struct {
	Name string `json:"name"`
	UUID string `json:"uuid,omitempty"`
	VG   string `json:"vg,omitempty"`
	LV   string `json:"lv,omitempty"`
	Thin bool   `json:"thin,omitempty"`
}

// MDInfo describes a Linux MD software RAID layer.
type MDInfo struct {
	Level      string `json:"level"`
	RaidDisks  *int   `json:"raid_disks,omitempty"`
	Degraded   *int   `json:"degraded,omitempty"`
	SyncAction string `json:"sync_action,omitempty"`
	ArrayState string `json:"array_state,omitempty"`
}

// RBDInfo describes a Ceph RBD kernel block device from /sys/bus/rbd/devices/<id>.
type RBDInfo struct {
	Pool        string `json:"pool,omitempty"`
	Image       string `json:"image,omitempty"`
	ClusterFSID string `json:"cluster_fsid,omitempty"`
}

// DeletedFDsInfo summarizes open-but-deleted files still holding disk space
// on the target mount, grouped by process.
type DeletedFDsInfo struct {
	Status         string             `json:"status"` // "ok" or "source_error"
	Reason         string             `json:"reason,omitempty"`
	TotalFiles     int                `json:"total_files"`
	TotalBytes     uint64             `json:"total_bytes"`
	UnreadablePIDs int                `json:"unreadable_pids"`
	Processes      []DeletedFDProcess `json:"processes,omitempty"`
}

// DeletedFDProcess summarizes deleted open files held by a single process.
type DeletedFDProcess struct {
	PID       int    `json:"pid"`
	Comm      string `json:"comm"`
	FileCount int    `json:"file_count"`
	Bytes     uint64 `json:"bytes"`
	Sample    string `json:"sample,omitempty"`
}

// FstabInfo summarizes comparison of a live mount against /etc/fstab.
type FstabInfo struct {
	Status       string   `json:"status"` // "matched", "absent", "not_applicable", "source_error"
	Reason       string   `json:"reason,omitempty"`
	Source       string   `json:"source,omitempty"`
	FSType       string   `json:"fs_type,omitempty"`
	Options      []string `json:"options,omitempty"`
	ConfiguredRO bool     `json:"configured_ro,omitempty"`
	LiveRO       bool     `json:"live_ro,omitempty"`
	Drift        []string `json:"drift,omitempty"`
}

// Ceiling represents one measurable capacity limit on the storage path
// (such as filesystem blocks or inodes) or a source error if it could not be read.
type Ceiling struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Source      string   `json:"source"`
	Limit       *uint64  `json:"limit"`
	Usage       *uint64  `json:"usage"`
	Headroom    *uint64  `json:"headroom"`
	Reserved    *uint64  `json:"reserved,omitempty"`
	UsedPercent *float64 `json:"used_percent"`
	Unit        string   `json:"unit"`
	Status      Status   `json:"status"`
	Notes       string   `json:"notes,omitempty"`
}

// Finding highlights an actionable condition discovered during inspection.
type Finding struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
}

// Summary aggregates report-level status for headlines and automation.
type Summary struct {
	Nearest     *string `json:"nearest"`
	Total       int     `json:"total"`
	Warned      int     `json:"warned"`
	NotMeasured int     `json:"not_measured"`
	HasWarnings bool    `json:"has_warnings"`
}
