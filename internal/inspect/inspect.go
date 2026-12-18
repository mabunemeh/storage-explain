package inspect

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"

	"github.com/mabunemeh/storage-explain/internal/blockstack"
	"github.com/mabunemeh/storage-explain/internal/deletedfds"
	"github.com/mabunemeh/storage-explain/internal/fstab"
	"github.com/mabunemeh/storage-explain/internal/kubelet"
	"github.com/mabunemeh/storage-explain/internal/model"
	"github.com/mabunemeh/storage-explain/internal/mountinfo"
	"github.com/mabunemeh/storage-explain/internal/statfs"
)

// ErrNothingReportable indicates that no storage report could be produced
// (for example, the target path does not exist or mountinfo cannot be read).
var ErrNothingReportable = errors.New("nothing reportable")

// Options configures a single storage-explain inspection.
type Options struct {
	Target      string
	Root        string
	WarnPercent int
}

// Run inspects Target and returns a structured Report.
func Run(opts Options) (model.Report, error) {
	if opts.WarnPercent < 1 || opts.WarnPercent > 100 {
		return model.Report{}, fmt.Errorf("invalid warn threshold %d (must be 1-100)", opts.WarnPercent)
	}

	resolvedTarget, err := resolveTargetPath(opts.Target, opts.Root)
	if err != nil {
		return model.Report{}, fmt.Errorf("%w: %v", ErrNothingReportable, err)
	}

	entries, err := mountinfo.ReadFromRoot(opts.Root)
	if err != nil {
		return model.Report{}, fmt.Errorf("%w: %v", ErrNothingReportable, err)
	}

	m, ok := mountinfo.ResolvePath(entries, resolvedTarget)
	if !ok {
		return model.Report{}, fmt.Errorf("%w: no mount covers %q", ErrNothingReportable, resolvedTarget)
	}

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

	bs := blockstack.Resolve(opts.Root, m.Major, m.Minor, m.Source)
	k8s := kubelet.Inspect(opts.Root, m.MountPoint, m.FSType, bs)
	dfds := deletedfds.Scan(opts.Root, deletedfds.Target{
		MountPoint: m.MountPoint,
		MountID:    m.MountID,
		Major:      m.Major,
		Minor:      m.Minor,
	})
	fsInfo := fstab.Inspect(opts.Root, m, k8s != nil)

	reader := statfs.NewReader(opts.Root)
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
			buildBlockCeiling(st, opts.WarnPercent),
			buildInodeCeiling(st, opts.WarnPercent),
		)
	}

	sortCeilings(ceilings)

	for _, c := range ceilings {
		if c.Status == model.StatusWarn && c.UsedPercent != nil {
			findings = append(findings, model.Finding{
				Code:     "ceiling.warn",
				Severity: model.SeverityWarn,
				Message:  fmt.Sprintf("%s usage %.1f%% is at or above warn threshold %d%%", c.Name, *c.UsedPercent, opts.WarnPercent),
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
		Target:        resolvedTarget,
		WarnPercent:   opts.WarnPercent,
		Mount:         mountModel,
		Kubernetes:    k8s,
		BlockStack:    &bs,
		DeletedFDs:    &dfds,
		Fstab:         &fsInfo,
		Ceilings:      ceilings,
		Findings:      findings,
		Summary:       summary,
	}, nil
}

const deletedFDsWarnMinBytes = 100 * 1024 * 1024 // 100 MiB

func evaluateDeletedFDsFindings(dfds model.DeletedFDsInfo, ceilings []model.Ceiling) []model.Finding {
	if dfds.Status != "ok" || dfds.TotalBytes == 0 {
		return nil
	}

	sev := model.SeverityInfo
	if dfds.TotalBytes >= deletedFDsWarnMinBytes {
		sev = model.SeverityWarn
	}
	for _, c := range ceilings {
		if c.Key == "blocks" {
			if c.Status == model.StatusWarn {
				sev = model.SeverityWarn
			}
			if c.Limit != nil && *c.Limit > 0 && dfds.TotalBytes*20 >= *c.Limit {
				sev = model.SeverityWarn
			}
		}
	}

	msg := fmt.Sprintf("%s held by %d open-but-deleted file(s) across %d process(es)",
		formatBytesBrief(dfds.TotalBytes), dfds.TotalFiles, len(dfds.Processes))
	if len(dfds.Processes) > 0 {
		top := dfds.Processes[0]
		msg += fmt.Sprintf(" (top: pid %d %s)", top.PID, top.Comm)
	}

	return []model.Finding{
		{
			Code:     "deleted_fds.space_held",
			Severity: sev,
			Message:  msg,
		},
	}
}

func evaluateFstabFindings(fsInfo model.FstabInfo, m mountinfo.Entry) []model.Finding {
	var out []model.Finding
	switch fsInfo.Status {
	case "absent":
		out = append(out, model.Finding{
			Code:     "fstab.missing_entry",
			Severity: model.SeverityInfo,
			Message:  fmt.Sprintf("mount point %s is not listed in /etc/fstab (will not auto-mount after reboot)", m.MountPoint),
		})
	case "matched":
		if !fsInfo.ConfiguredRO && fsInfo.LiveRO {
			out = append(out, model.Finding{
				Code:     "fstab.rw_to_ro_drift",
				Severity: model.SeverityWarn,
				Message:  "configured rw in /etc/fstab, currently mounted ro",
			})
		} else if fsInfo.ConfiguredRO && !fsInfo.LiveRO {
			out = append(out, model.Finding{
				Code:     "fstab.ro_to_rw_drift",
				Severity: model.SeverityInfo,
				Message:  "configured ro in /etc/fstab, currently mounted rw",
			})
		}
		if fsInfo.FSType != "" && fsInfo.FSType != "auto" && fsInfo.FSType != m.FSType {
			out = append(out, model.Finding{
				Code:     "fstab.fstype_mismatch",
				Severity: model.SeverityWarn,
				Message:  fmt.Sprintf("configured fs_type %s in /etc/fstab, live mount is %s", fsInfo.FSType, m.FSType),
			})
		}
		for _, d := range fsInfo.Drift {
			if len(d) >= len("fstab options missing") && d[:len("fstab options missing")] == "fstab options missing" {
				out = append(out, model.Finding{
					Code:     "fstab.option_drift",
					Severity: model.SeverityInfo,
					Message:  d,
				})
			}
		}
	}
	return out
}

func evaluateKubernetesFindings(k8s *model.KubernetesInfo) []model.Finding {
	if k8s == nil {
		return nil
	}
	var out []model.Finding
	if k8s.VolumePlugin == "empty-dir" && k8s.Medium == "memory" {
		out = append(out, model.Finding{
			Code:     "k8s.emptydir_memory",
			Severity: model.SeverityInfo,
			Message:  fmt.Sprintf("emptyDir volume %q uses memory medium (tmpfs; counts against pod memory limit)", k8s.VolumeName),
		})
	}
	if k8s.DriverMode == "ephemeral" {
		out = append(out, model.Finding{
			Code:     "k8s.ephemeral_csi",
			Severity: model.SeverityInfo,
			Message:  "CSI volume is mounted in ephemeral mode (data does not outlive the pod)",
		})
	}
	if k8s.Scope == "csi_globalmount" {
		out = append(out, model.Finding{
			Code:     "k8s.csi_globalmount",
			Severity: model.SeverityInfo,
			Message:  "target is a CSI node staging globalmount rather than a pod volume mount",
		})
	}
	if k8s.VolumePlugin == "csi" && !k8s.VolDataRead && k8s.VolDataError != "" {
		out = append(out, model.Finding{
			Code:     "k8s.vol_data_unreadable",
			Severity: model.SeverityInfo,
			Message:  fmt.Sprintf("kubelet vol_data.json could not be read (%s)", k8s.VolDataError),
		})
	}
	return out
}

func evaluateBlockStackFindings(bs model.BlockStack, m mountinfo.Entry) []model.Finding {
	if bs.Status != model.BlockStackOK {
		return nil
	}
	var out []model.Finding
	for _, dev := range bs.Devices {
		if dev.MD != nil {
			if dev.MD.Degraded != nil && *dev.MD.Degraded > 0 {
				out = append(out, model.Finding{
					Code:     "block.mdraid_degraded",
					Severity: model.SeverityWarn,
					Message:  fmt.Sprintf("MD RAID device %s (%s) is degraded (%d missing disk(s))", dev.Name, dev.MD.Level, *dev.MD.Degraded),
				})
			}
			if dev.MD.SyncAction != "" && dev.MD.SyncAction != "idle" {
				out = append(out, model.Finding{
					Code:     "block.mdraid_sync",
					Severity: model.SeverityInfo,
					Message:  fmt.Sprintf("MD RAID device %s sync_action is %s", dev.Name, dev.MD.SyncAction),
				})
			}
		}
		if dev.ReadOnly {
			sev := model.SeverityInfo
			if !m.IsReadOnly() || m.HasOption("errors=remount-ro") {
				sev = model.SeverityWarn
			}
			out = append(out, model.Finding{
				Code:     "block.device_readonly",
				Severity: sev,
				Message:  fmt.Sprintf("underlying block device %s (%s) is read-only (ro=1)", dev.Name, dev.Kind),
			})
		}
	}
	return out
}

func resolveTargetPath(target, root string) (string, error) {
	if target == "" {
		return "", errors.New("empty target path")
	}
	if root != "" {
		// Under --root (offline snapshot or container /host), normalize as POSIX path
		// without consulting the local machine's symlinks.
		clean := path.Clean(target)
		if clean == "." || clean[0] != '/' {
			return "", fmt.Errorf("target path under --root must be absolute, got %q", target)
		}
		return clean, nil
	}

	abs, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("resolve path %q: %w", target, err)
	}
	if _, err := os.Stat(abs); err != nil {
		return "", fmt.Errorf("stat %q: %w", abs, err)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	return filepath.ToSlash(abs), nil
}

func buildBlockCeiling(st statfs.Stats, warnPct int) model.Ceiling {
	if st.BlockSize == 0 || st.Blocks == 0 {
		return model.Ceiling{
			Key:    "blocks",
			Name:   "blocks",
			Source: "statfs",
			Unit:   "bytes",
			Status: model.StatusUnmeasured,
			Notes:  "filesystem reports zero total blocks",
		}
	}

	total := st.Blocks * st.BlockSize
	var usedBlocks uint64
	if st.Blocks >= st.Bfree {
		usedBlocks = st.Blocks - st.Bfree
	}
	used := usedBlocks * st.BlockSize
	avail := st.Bavail * st.BlockSize

	var reserved uint64
	if st.Bfree > st.Bavail {
		reserved = (st.Bfree - st.Bavail) * st.BlockSize
	}

	// Non-root effective ceiling matches df(1): a non-root process hits ENOSPC
	// once used reaches (used + avail), even if root-reserved blocks remain.
	effectiveTotal := used + avail
	if effectiveTotal == 0 {
		return model.Ceiling{
			Key:    "blocks",
			Name:   "blocks",
			Source: "statfs",
			Limit:  ptrUint64(total),
			Usage:  ptrUint64(used),
			Unit:   "bytes",
			Status: model.StatusUnmeasured,
			Notes:  "no non-root addressable blocks reported",
		}
	}

	pct := round2((float64(used) / float64(effectiveTotal)) * 100.0)
	status := model.StatusOK
	if pct >= float64(warnPct) {
		status = model.StatusWarn
	}

	var notes string
	var reservedPtr *uint64
	if reserved > 0 {
		reservedPtr = ptrUint64(reserved)
		notes = fmt.Sprintf("%s reserved for root (non-root ceiling)", formatBytesBrief(reserved))
	}

	return model.Ceiling{
		Key:         "blocks",
		Name:        "blocks",
		Source:      "statfs",
		Limit:       ptrUint64(total),
		Usage:       ptrUint64(used),
		Headroom:    ptrUint64(avail),
		Reserved:    reservedPtr,
		UsedPercent: ptrFloat64(pct),
		Unit:        "bytes",
		Status:      status,
		Notes:       notes,
	}
}

func buildInodeCeiling(st statfs.Stats, warnPct int) model.Ceiling {
	if st.Files == 0 {
		return model.Ceiling{
			Key:    "inodes",
			Name:   "inodes",
			Source: "statfs",
			Unit:   "inodes",
			Status: model.StatusUnmeasured,
			Notes:  "filesystem does not report inode totals",
		}
	}

	var used uint64
	if st.Files >= st.Ffree {
		used = st.Files - st.Ffree
	}
	headroom := st.Ffree
	pct := round2((float64(used) / float64(st.Files)) * 100.0)
	status := model.StatusOK
	if pct >= float64(warnPct) {
		status = model.StatusWarn
	}

	return model.Ceiling{
		Key:         "inodes",
		Name:        "inodes",
		Source:      "statfs",
		Limit:       ptrUint64(st.Files),
		Usage:       ptrUint64(used),
		Headroom:    ptrUint64(headroom),
		UsedPercent: ptrFloat64(pct),
		Unit:        "inodes",
		Status:      status,
	}
}

func sortCeilings(ceilings []model.Ceiling) {
	rank := func(c model.Ceiling) int {
		switch c.Status {
		case model.StatusWarn, model.StatusOK:
			if c.UsedPercent != nil {
				return 0
			}
			return 1
		case model.StatusUnmeasured:
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(ceilings, func(i, j int) bool {
		ri, rj := rank(ceilings[i]), rank(ceilings[j])
		if ri != rj {
			return ri < rj
		}
		if ri == 0 {
			pi, pj := *ceilings[i].UsedPercent, *ceilings[j].UsedPercent
			if pi != pj {
				return pi > pj
			}
		}
		return ceilings[i].Key < ceilings[j].Key
	})
}

func summarize(ceilings []model.Ceiling, findings []model.Finding) model.Summary {
	var s model.Summary
	s.Total = len(ceilings)
	for _, c := range ceilings {
		switch c.Status {
		case model.StatusWarn:
			s.Warned++
			if s.Nearest == nil && c.UsedPercent != nil {
				k := c.Key
				s.Nearest = &k
			}
		case model.StatusOK:
			if s.Nearest == nil && c.UsedPercent != nil {
				k := c.Key
				s.Nearest = &k
			}
		case model.StatusUnmeasured, model.StatusSourceError:
			s.NotMeasured++
		}
	}
	for _, f := range findings {
		if f.Severity == model.SeverityWarn {
			s.HasWarnings = true
			break
		}
	}
	if s.Warned > 0 {
		s.HasWarnings = true
	}
	return s
}

func formatBytesBrief(b uint64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	val := float64(b)
	idx := 0
	for val >= 1024 && idx < len(units)-1 {
		val /= 1024
		idx++
	}
	// Round down to 1 decimal to avoid overstating available headroom or understating risk.
	floored := math.Floor(val*10) / 10
	return fmt.Sprintf("%.1f %s", floored, units[idx])
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func ptrUint64(v uint64) *uint64    { return &v }
func ptrFloat64(v float64) *float64 { return &v }

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
