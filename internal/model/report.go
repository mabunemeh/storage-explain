package model

// SchemaVersion identifies the JSON output contract for storage-explain.
const SchemaVersion = "0.1"

// Status describes the evaluation state of a single ceiling reading.
type Status string

const (
	StatusOK          Status = "ok"
	StatusWarn        Status = "warn"
	StatusUnmeasured  Status = "unmeasured"
	StatusSourceError Status = "source_error"
)

// Severity classifies a diagnostic finding.
type Severity string

const (
	SeverityInfo Severity = "info"
	SeverityWarn Severity = "warn"
)

// Report is the top-level structured output for a storage-explain inspection.
// Fields are ordered intentionally for readable JSON output and extensible
// across future milestones (block stack, Kubernetes/OpenShift, deleted FDs, fstab).
type Report struct {
	SchemaVersion string    `json:"schema_version"`
	Target        string    `json:"target"`
	WarnPercent   int       `json:"warn_percent"`
	Mount         MountInfo `json:"mount"`
	Ceilings      []Ceiling `json:"ceilings"`
	Findings      []Finding `json:"findings"`
	Summary       Summary   `json:"summary"`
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
