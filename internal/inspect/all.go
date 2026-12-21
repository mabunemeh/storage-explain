package inspect

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/mabunemeh/storage-explain/internal/blockstack"
	"github.com/mabunemeh/storage-explain/internal/deletedfds"
	"github.com/mabunemeh/storage-explain/internal/fstab"
	"github.com/mabunemeh/storage-explain/internal/kubelet"
	"github.com/mabunemeh/storage-explain/internal/model"
	"github.com/mabunemeh/storage-explain/internal/mountinfo"
	"github.com/mabunemeh/storage-explain/internal/statfs"
)

// AllOptions configures a host-wide or kubelet-filtered mount triage scan.
type AllOptions struct {
	Root        string
	WarnPercent int
	KubeletOnly bool
}

// skippedAllFSTypes are virtual/kernel filesystems omitted from host-wide `all` triage
// unless they represent a kubelet volume mount (such as memory-backed emptyDir tmpfs).
var skippedAllFSTypes = map[string]bool{
	"autofs":          true,
	"binfmt_misc":     true,
	"bpf":             true,
	"cgroup":          true,
	"cgroup2":         true,
	"configfs":        true,
	"debugfs":         true,
	"devpts":          true,
	"devtmpfs":        true,
	"efivarfs":        true,
	"fuse.gvfsd-fuse": true,
	"fuse.lxcfs":      true,
	"fuse.portal":     true,
	"fuse.snapfuse":   true,
	"fusectl":         true,
	"hugetlbfs":       true,
	"mqueue":          true,
	"nsfs":            true,
	"overlay":         true,
	"proc":            true,
	"pstore":          true,
	"ramfs":           true,
	"rootfs":          true,
	"rpc_pipefs":      true,
	"securityfs":      true,
	"selinuxfs":       true,
	"squashfs":        true,
	"sysfs":           true,
	"tmpfs":           true,
	"tracefs":         true,
}

// RunAll scans all real mounts (or only kubelet mounts when opts.KubeletOnly is true)
// and ranks them nearest ceiling / highest urgency first.
func RunAll(opts AllOptions) (model.AllReport, error) {
	if opts.WarnPercent < 1 || opts.WarnPercent > 100 {
		return model.AllReport{}, fmt.Errorf("invalid warn threshold %d (must be 1-100)", opts.WarnPercent)
	}

	entries, err := mountinfo.ReadFromRoot(opts.Root)
	if err != nil {
		return model.AllReport{}, fmt.Errorf("%w: %v", ErrNothingReportable, err)
	}

	// Keep only the active (last) entry per mount point so overmounts are not duplicated.
	activeByMP := make(map[string]mountinfo.Entry, len(entries))
	var orderedMPs []string
	for _, e := range entries {
		mp := path.Clean(e.MountPoint)
		if _, seen := activeByMP[mp]; !seen {
			orderedMPs = append(orderedMPs, mp)
		}
		activeByMP[mp] = e
	}

	// Pre-detect kubelet mounts so we can deduplicate CSI globalmounts when a pod
	// volume mount already exposes the same backing major:minor device.
	podMountDevs := make(map[string]bool)
	kubeInfoByMP := make(map[string]*model.KubernetesInfo)
	for _, mp := range orderedMPs {
		e := activeByMP[mp]
		k := kubelet.Inspect(opts.Root, e.MountPoint, e.FSType, model.BlockStack{})
		if k != nil {
			kubeInfoByMP[mp] = k
			if k.Scope == "pod_volume" && e.Major > 0 {
				podMountDevs[fmt.Sprintf("%d:%d", e.Major, e.Minor)] = true
			}
		}
	}

	reader := statfs.NewReader(opts.Root)
	var rows []model.MountTriageRow

	for _, mp := range orderedMPs {
		e := activeByMP[mp]
		kPre := kubeInfoByMP[mp]

		if opts.KubeletOnly && kPre == nil {
			continue
		}
		// Skip staging globalmount duplicates when an active pod volume uses the same block device.
		if kPre != nil && kPre.Scope == "csi_globalmount" && e.Major > 0 && podMountDevs[fmt.Sprintf("%d:%d", e.Major, e.Minor)] {
			continue
		}
		// In host-wide mode, skip pseudo/virtual filesystems unless they are kubelet mounts.
		if !opts.KubeletOnly && kPre == nil && skippedAllFSTypes[e.FSType] {
			continue
		}

		rep := inspectMountEntry(opts.Root, e.MountPoint, e, opts.WarnPercent, reader)
		rows = append(rows, buildTriageRow(rep))
	}

	if len(rows) == 0 {
		if opts.KubeletOnly {
			return model.AllReport{}, fmt.Errorf("%w: no kubelet volume mounts found", ErrNothingReportable)
		}
		return model.AllReport{}, fmt.Errorf("%w: no reportable mounts found", ErrNothingReportable)
	}

	sortTriageRows(rows)

	mode := "all"
	if opts.KubeletOnly {
		mode = "kubelet"
	}

	var summary model.AllSummary
	summary.Total = len(rows)
	for _, r := range rows {
		if r.HasWarnings {
			summary.Warned++
			summary.HasWarnings = true
		}
		if r.Status == model.StatusUnmeasured || r.Status == model.StatusSourceError {
			summary.Unmeasured++
		}
		if summary.Nearest == nil && r.UsedPercent != nil {
			label := rowDisplayLabel(r, opts.KubeletOnly)
			summary.Nearest = &label
		}
	}

	return model.AllReport{
		SchemaVersion: model.AllSchemaVersion,
		Mode:          mode,
		WarnPercent:   opts.WarnPercent,
		Mounts:        rows,
		Summary:       summary,
	}, nil
}

func inspectMountEntry(root, target string, m mountinfo.Entry, warnPct int, reader statfs.Reader) model.Report {
	mountModel := model.MountInfo{
		MountID:      m.MountID,
		ParentID:     m.ParentID,
		Major:        m.Major,
		Minor:        m.Minor,
		Root:         m.Root,
		MountPoint:   m.MountPoint,
		FSType:       m.FSType,
		Source:       m.Source,
		MountOptions: nonNilSlice(m.MountOptions),
		SuperOptions: nonNilSlice(m.SuperOptions),
		ReadOnly:     m.IsReadOnly(),
	}

	bs := blockstack.Resolve(root, m.Major, m.Minor, m.Source)
	k8s := kubelet.Inspect(root, m.MountPoint, m.FSType, bs)
	dfds := deletedfds.Scan(root, deletedfds.Target{
		MountPoint: m.MountPoint,
		MountID:    m.MountID,
		Major:      m.Major,
		Minor:      m.Minor,
	})
	fsInfo := fstab.Inspect(root, m, k8s != nil)

	st, statErr := reader.Read(m.MountPoint)

	var ceilings []model.Ceiling
	var findings []model.Finding

	if statErr != nil {
		ceilings = append(ceilings, model.Ceiling{
			Key:    "statfs.source_error",
			Name:   "statfs",
			Source: "statfs",
			Unit:   "n/a",
			Status: model.StatusSourceError,
			Notes:  statErr.Error(),
		})
	} else {
		ceilings = append(ceilings,
			buildBlockCeiling(st, warnPct),
			buildInodeCeiling(st, warnPct),
		)
	}

	sortCeilings(ceilings)

	for _, c := range ceilings {
		if c.Status == model.StatusWarn && c.UsedPercent != nil {
			findings = append(findings, model.Finding{
				Code:     "ceiling.warn",
				Severity: model.SeverityWarn,
				Message:  fmt.Sprintf("%s usage %.1f%% is at or above warn threshold %d%%", c.Name, *c.UsedPercent, warnPct),
			})
		}
	}

	if m.IsReadOnly() {
		if m.HasOption("errors=remount-ro") {
			findings = append(findings, model.Finding{
				Code:     "mount.readonly_remount",
				Severity: model.SeverityWarn,
				Message:  "mount is read-only with errors=remount-ro (possible filesystem error remount)",
			})
		} else {
			findings = append(findings, model.Finding{
				Code:     "mount.readonly",
				Severity: model.SeverityInfo,
				Message:  "mount is read-only (ro)",
			})
		}
	}

	findings = append(findings, evaluateBlockStackFindings(bs, m)...)
	findings = append(findings, evaluateKubernetesFindings(k8s)...)
	findings = append(findings, evaluateDeletedFDsFindings(dfds, ceilings)...)
	findings = append(findings, evaluateFstabFindings(fsInfo, m)...)

	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Severity == findings[j].Severity {
			return false
		}
		return findings[i].Severity == model.SeverityWarn
	})

	summary := summarize(ceilings, findings)
	if findings == nil {
		findings = []model.Finding{}
	}

	return model.Report{
		SchemaVersion: model.SchemaVersion,
		Target:        target,
		WarnPercent:   warnPct,
		Mount:         mountModel,
		Kubernetes:    k8s,
		BlockStack:    &bs,
		DeletedFDs:    &dfds,
		Fstab:         &fsInfo,
		Ceilings:      ceilings,
		Findings:      findings,
		Summary:       summary,
	}
}

func buildTriageRow(rep model.Report) model.MountTriageRow {
	row := model.MountTriageRow{
		MountPoint:  rep.Mount.MountPoint,
		FSType:      rep.Mount.FSType,
		Source:      rep.Mount.Source,
		ReadOnly:    rep.Mount.ReadOnly,
		HasWarnings: rep.Summary.HasWarnings,
		Kubernetes:  rep.Kubernetes,
		Status:      model.StatusUnmeasured,
	}

	if rep.BlockStack != nil && rep.BlockStack.Status == model.BlockStackOK {
		row.RootDevice = rep.BlockStack.RootDevice
	}
	if rep.DeletedFDs != nil && rep.DeletedFDs.Status == "ok" {
		row.DeletedFDBytes = rep.DeletedFDs.TotalBytes
	}

	if len(rep.Ceilings) > 0 {
		top := rep.Ceilings[0]
		row.NearestCeiling = top.Name
		row.UsedPercent = top.UsedPercent
		row.Headroom = top.Headroom
		row.HeadroomUnit = top.Unit
		row.Status = top.Status
	}

	var noteParts []string
	if rep.Kubernetes != nil && rep.Kubernetes.MatchedDevice != "" {
		noteParts = append(noteParts, rep.Kubernetes.MatchedDevice)
	} else if row.RootDevice != "" && rep.Kubernetes != nil {
		noteParts = append(noteParts, row.RootDevice)
	}

	for _, f := range rep.Findings {
		if f.Severity == model.SeverityWarn {
			row.WarningCount++
		}
		switch f.Code {
		case "mount.readonly_remount":
			noteParts = append(noteParts, "ro + errors=remount-ro")
		case "fstab.rw_to_ro_drift":
			noteParts = append(noteParts, "fstab rw->ro drift")
		case "block.mdraid_degraded":
			noteParts = append(noteParts, f.Message)
		case "deleted_fds.space_held":
			if rep.DeletedFDs != nil && rep.DeletedFDs.TotalBytes > 0 {
				msg := fmt.Sprintf("%s deleted FDs", formatBytesBrief(rep.DeletedFDs.TotalBytes))
				if len(rep.DeletedFDs.Processes) > 0 {
					top := rep.DeletedFDs.Processes[0]
					msg += fmt.Sprintf(" (pid %d %s)", top.PID, top.Comm)
				}
				noteParts = append(noteParts, msg)
			}
		case "k8s.emptydir_memory":
			noteParts = append(noteParts, "pod memory medium")
		case "fstab.missing_entry":
			noteParts = append(noteParts, "not in /etc/fstab")
		}
	}

	// If a non-ceiling warning triggered (e.g. degraded RAID or ro remount), mark row status warn.
	if row.HasWarnings && row.Status == model.StatusOK {
		row.Status = model.StatusWarn
	}

	row.Notes = strings.Join(noteParts, "; ")
	return row
}

func sortTriageRows(rows []model.MountTriageRow) {
	rank := func(r model.MountTriageRow) int {
		if r.HasWarnings && r.UsedPercent != nil {
			return 0
		}
		if r.HasWarnings {
			return 1
		}
		if r.UsedPercent != nil {
			return 2
		}
		return 3
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ri, rj := rank(rows[i]), rank(rows[j])
		if ri != rj {
			return ri < rj
		}
		if rows[i].UsedPercent != nil && rows[j].UsedPercent != nil {
			pi, pj := *rows[i].UsedPercent, *rows[j].UsedPercent
			if pi != pj {
				return pi > pj
			}
		}
		return rows[i].MountPoint < rows[j].MountPoint
	})
}

func rowDisplayLabel(r model.MountTriageRow, kubeletMode bool) string {
	if kubeletMode && r.Kubernetes != nil {
		if r.Kubernetes.PVName != "" {
			return r.Kubernetes.PVName
		}
		if r.Kubernetes.VolumeName != "" {
			return r.Kubernetes.VolumeName
		}
	}
	return r.MountPoint
}
