package model

// AllSchemaVersion identifies the JSON output contract for `storage-explain all`.
const AllSchemaVersion = "0.6"

// AllReport is the top-level structured output for `storage-explain all`
// and `storage-explain all --kubelet`.
type AllReport struct {
	SchemaVersion string           `json:"schema_version"`
	Mode          string           `json:"mode"` // "all" or "kubelet"
	WarnPercent   int              `json:"warn_percent"`
	Mounts        []MountTriageRow `json:"mounts"`
	Summary       AllSummary       `json:"summary"`
}

// MountTriageRow summarizes one inspected mount in a host-wide or kubelet triage table.
type MountTriageRow struct {
	MountPoint     string          `json:"mount_point"`
	FSType         string          `json:"fs_type"`
	Source         string          `json:"source"`
	ReadOnly       bool            `json:"read_only"`
	NearestCeiling string          `json:"nearest_ceiling,omitempty"`
	UsedPercent    *float64        `json:"used_percent"`
	Headroom       *uint64         `json:"headroom"`
	HeadroomUnit   string          `json:"headroom_unit,omitempty"`
	Status         Status          `json:"status"`
	HasWarnings    bool            `json:"has_warnings"`
	WarningCount   int             `json:"warning_count"`
	RootDevice     string          `json:"root_device,omitempty"`
	DeletedFDBytes uint64          `json:"deleted_fd_bytes,omitempty"`
	Kubernetes     *KubernetesInfo `json:"kubernetes,omitempty"`
	Notes          string          `json:"notes,omitempty"`
}

// AllSummary aggregates counts across all mounts in an AllReport.
type AllSummary struct {
	Total       int     `json:"total"`
	Warned      int     `json:"warned"`
	Unmeasured  int     `json:"unmeasured"`
	Nearest     *string `json:"nearest"`
	HasWarnings bool    `json:"has_warnings"`
}
