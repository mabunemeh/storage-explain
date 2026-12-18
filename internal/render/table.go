package render

import (
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/mabunemeh/storage-explain/internal/model"
)

// TableOptions controls human-readable table rendering.
type TableOptions struct {
	Wide     bool
	MaxWidth int // 0 means no truncation (e.g. piped output or --wide)
}

// Table renders a human-readable report to w.
func Table(w io.Writer, r model.Report, opts TableOptions) error {
	var b strings.Builder

	b.WriteString("storage-explain\n")
	b.WriteString(formatHeadline(r))
	b.WriteByte('\n')
	fmt.Fprintf(&b, "target: %s\n", r.Target)

	access := "rw"
	if r.Mount.ReadOnly {
		access = "ro"
	}
	fmt.Fprintf(&b, "mount:  %s (%s, %s, %s, %d:%d)\n",
		r.Mount.MountPoint, r.Mount.FSType, r.Mount.Source, access, r.Mount.Major, r.Mount.Minor)

	if r.Kubernetes != nil {
		renderKubernetes(&b, *r.Kubernetes)
	}

	headers := []string{"Name", "Source", "Limit", "Usage", "Headroom", "Used", "Unit", "Status", "Notes"}
	rows := make([][]string, 0, len(r.Ceilings))
	for _, c := range r.Ceilings {
		rows = append(rows, []string{
			c.Name,
			c.Source,
			formatAmount(c.Limit, c.Unit),
			formatAmount(c.Usage, c.Unit),
			formatAmount(c.Headroom, c.Unit),
			formatPercent(c.UsedPercent),
			c.Unit,
			string(c.Status),
			c.Notes,
		})
	}

	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}

	// Calculate Notes column cap if terminal width truncation is active.
	notesCap := 0
	truncated := false
	if !opts.Wide && opts.MaxWidth > 0 {
		prefixWidth := 0
		for i := 0; i < len(headers)-1; i++ {
			prefixWidth += widths[i] + 2
		}
		avail := opts.MaxWidth - prefixWidth
		if avail < 10 {
			avail = 10
		}
		notesCap = avail
	}

	b.WriteByte('\n')
	writeRow(&b, headers, widths, 0, nil)
	for _, row := range rows {
		writeRow(&b, row, widths, notesCap, &truncated)
	}

	if truncated {
		fmt.Fprintf(&b, "notes truncated to fit %d columns; --wide shows them in full\n", opts.MaxWidth)
	}

	if r.BlockStack != nil {
		renderBlockStack(&b, *r.BlockStack)
	}

	if r.DeletedFDs != nil {
		renderDeletedFDs(&b, *r.DeletedFDs)
	}

	if r.Fstab != nil {
		renderFstab(&b, *r.Fstab)
	}

	if len(r.Findings) > 0 {
		b.WriteString("\nfindings:\n")
		for _, f := range r.Findings {
			fmt.Fprintf(&b, "  [%s] %s\n", f.Severity, f.Message)
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
}

func renderDeletedFDs(b *strings.Builder, d model.DeletedFDsInfo) {
	if d.Status == "source_error" {
		b.WriteString("\ndeleted open files:\n")
		fmt.Fprintf(b, "  [source_error] %s\n", d.Reason)
		return
	}
	if d.TotalFiles == 0 && d.UnreadablePIDs == 0 {
		return
	}
	b.WriteString("\ndeleted open files:\n")
	if d.TotalFiles == 0 {
		fmt.Fprintf(b, "  none observed (%s unreadable; run as root for full scan)\n",
			plural(d.UnreadablePIDs, "process", "processes"))
		return
	}
	line := fmt.Sprintf("  total: %s across %s", FormatBytes(d.TotalBytes), plural(d.TotalFiles, "file", "files"))
	if d.UnreadablePIDs > 0 {
		line += fmt.Sprintf(" (%s unreadable)", plural(d.UnreadablePIDs, "process", "processes"))
	}
	b.WriteString(line)
	b.WriteByte('\n')
	for _, p := range d.Processes {
		pLine := fmt.Sprintf("  pid %d (%s)  %s  %s",
			p.PID, p.Comm, plural(p.FileCount, "file", "files"), FormatBytes(p.Bytes))
		if p.Sample != "" {
			pLine += "  " + p.Sample
		}
		b.WriteString(pLine)
		b.WriteByte('\n')
	}
}

func renderFstab(b *strings.Builder, f model.FstabInfo) {
	switch f.Status {
	case "", "not_applicable":
		return
	case "source_error":
		b.WriteString("\nfstab:\n")
		fmt.Fprintf(b, "  [source_error] %s\n", f.Reason)
	case "absent":
		b.WriteString("\nfstab:\n")
		fmt.Fprintf(b, "  absent (%s)\n", f.Reason)
	case "matched":
		b.WriteString("\nfstab:\n")
		opts := strings.Join(f.Options, ",")
		if len(f.Drift) == 0 {
			fmt.Fprintf(b, "  matched (%s, %s, %s, no drift)\n", f.Source, f.FSType, opts)
		} else {
			fmt.Fprintf(b, "  entry: %s (%s, %s)\n", f.Source, f.FSType, opts)
			for _, d := range f.Drift {
				fmt.Fprintf(b, "  drift: %s\n", d)
			}
		}
	}
}

func renderKubernetes(b *strings.Builder, k model.KubernetesInfo) {
	b.WriteString("\nkubernetes:\n")
	fmt.Fprintf(b, "  scope:   %s (%s)\n", k.Scope, k.VolumePlugin)
	if k.PodUID != "" {
		fmt.Fprintf(b, "  pod uid: %s\n", k.PodUID)
	}
	if k.PVName != "" {
		fmt.Fprintf(b, "  pv:      %s\n", k.PVName)
	}
	if k.VolumeName != "" && k.VolumeName != k.PVName {
		fmt.Fprintf(b, "  volume:  %s\n", k.VolumeName)
	}
	if k.Medium != "" {
		fmt.Fprintf(b, "  medium:  %s\n", k.Medium)
	}
	if k.CSIDriver != "" {
		if k.DriverHint != "" {
			fmt.Fprintf(b, "  driver:  %s (%s)\n", k.CSIDriver, k.DriverHint)
		} else {
			fmt.Fprintf(b, "  driver:  %s\n", k.CSIDriver)
		}
	}
	if k.VolumeHandle != "" {
		fmt.Fprintf(b, "  handle:  %s\n", k.VolumeHandle)
	}
	if k.DriverMode != "" && k.DriverMode != "persistent" {
		fmt.Fprintf(b, "  mode:    %s\n", k.DriverMode)
	}
	if k.NodeName != "" {
		fmt.Fprintf(b, "  node:    %s\n", k.NodeName)
	}
	if k.MatchedDevice != "" {
		if k.MatchReason != "" {
			fmt.Fprintf(b, "  device:  %s (%s)\n", k.MatchedDevice, k.MatchReason)
		} else {
			fmt.Fprintf(b, "  device:  %s\n", k.MatchedDevice)
		}
	}
	if k.VolumePlugin == "csi" && !k.VolDataRead && k.VolDataError != "" {
		fmt.Fprintf(b, "  vol_data: unavailable (%s)\n", k.VolDataError)
	}
}

func renderBlockStack(b *strings.Builder, bs model.BlockStack) {
	b.WriteString("\nblock stack:\n")
	switch bs.Status {
	case model.BlockStackSourceError:
		fmt.Fprintf(b, "  [source_error] %s\n", bs.Reason)
		return
	case model.BlockStackNotApplicable:
		fmt.Fprintf(b, "  (none: %s)\n", bs.Reason)
		return
	}

	if len(bs.Devices) == 0 {
		b.WriteString("  (empty)\n")
		return
	}

	byName := make(map[string]model.BlockDevice, len(bs.Devices))
	for _, d := range bs.Devices {
		byName[d.Name] = d
	}

	rootName := bs.RootDevice
	if rootName == "" {
		rootName = bs.Devices[0].Name
	}

	visited := make(map[string]bool)
	var walk func(name, prefix string, isRoot, isLast bool)
	walk = func(name, prefix string, isRoot, isLast bool) {
		dev, ok := byName[name]
		if !ok {
			branch := "└─ "
			if !isLast {
				branch = "├─ "
			}
			if isRoot {
				fmt.Fprintf(b, "  %s (unresolved)\n", name)
			} else {
				fmt.Fprintf(b, "  %s%s%s (unresolved)\n", prefix, branch, name)
			}
			return
		}

		label := formatBlockDevice(dev)
		if isRoot {
			fmt.Fprintf(b, "  %s\n", label)
		} else {
			branch := "└─ "
			if !isLast {
				branch = "├─ "
			}
			fmt.Fprintf(b, "  %s%s%s\n", prefix, branch, label)
		}

		if visited[name] {
			return
		}
		visited[name] = true

		nextPrefix := prefix
		if !isRoot {
			if isLast {
				nextPrefix += "   "
			} else {
				nextPrefix += "│  "
			}
		}

		for i, slave := range dev.Slaves {
			walk(slave, nextPrefix, false, i == len(dev.Slaves)-1)
		}
	}

	walk(rootName, "", true, true)
}

func formatBlockDevice(d model.BlockDevice) string {
	parts := []string{d.Kind}
	if d.SizeBytes != nil && *d.SizeBytes > 0 {
		parts = append(parts, FormatBytes(*d.SizeBytes))
	}

	if d.DM != nil {
		if d.DM.VG != "" && d.DM.LV != "" {
			parts = append(parts, d.DM.VG+"/"+d.DM.LV)
		} else if d.DM.Name != "" {
			parts = append(parts, d.DM.Name)
		}
		if d.DM.Thin {
			parts = append(parts, "thin")
		}
	}

	if d.MD != nil {
		if d.MD.Level != "" {
			parts = append(parts, d.MD.Level)
		}
		if d.MD.Degraded != nil && *d.MD.Degraded > 0 {
			parts = append(parts, fmt.Sprintf("degraded=%d", *d.MD.Degraded))
		}
		if d.MD.SyncAction != "" && d.MD.SyncAction != "idle" {
			parts = append(parts, "sync="+d.MD.SyncAction)
		}
	}

	if d.RBD != nil {
		if d.RBD.Pool != "" {
			parts = append(parts, "pool="+d.RBD.Pool)
		}
		if d.RBD.Image != "" {
			parts = append(parts, "image="+d.RBD.Image)
		}
	}

	if d.BackingFile != "" {
		parts = append(parts, "backing="+d.BackingFile)
	}
	if d.Serial != "" {
		parts = append(parts, "serial="+d.Serial)
	}
	if d.Model != "" {
		parts = append(parts, d.Model)
	}
	if d.ReadOnly {
		parts = append(parts, "ro")
	}
	if d.Rotational != nil && len(d.Slaves) == 0 {
		if *d.Rotational {
			parts = append(parts, "HDD")
		} else {
			parts = append(parts, "SSD")
		}
	}

	return fmt.Sprintf("%s (%s)", d.Name, strings.Join(parts, ", "))
}

func formatHeadline(r model.Report) string {
	var parts []string
	if r.Summary.Nearest != nil {
		for _, c := range r.Ceilings {
			if c.Key == *r.Summary.Nearest && c.UsedPercent != nil {
				parts = append(parts, fmt.Sprintf("nearest ceiling: %s %.1f%% (%s of %s)",
					c.Name, *c.UsedPercent, formatAmount(c.Usage, c.Unit), formatAmount(c.Limit, c.Unit)))
				break
			}
		}
	} else {
		parts = append(parts, "nearest ceiling: none measured")
	}

	if r.Summary.NotMeasured > 0 {
		noun := "ceilings"
		if r.Summary.NotMeasured == 1 {
			noun = "ceiling"
		}
		parts = append(parts, fmt.Sprintf("(%d %s not measured)", r.Summary.NotMeasured, noun))
	}
	return strings.Join(parts, " ")
}

func writeRow(b *strings.Builder, cols []string, widths []int, notesCap int, truncated *bool) {
	last := len(cols) - 1
	for i, col := range cols {
		val := col
		if i == last {
			if notesCap > 0 && len(val) > notesCap {
				if notesCap > 3 {
					val = val[:notesCap-3] + "..."
				} else {
					val = val[:notesCap]
				}
				if truncated != nil {
					*truncated = true
				}
			}
			if val != "" {
				b.WriteString(val)
			}
			break
		}
		b.WriteString(val)
		pad := widths[i] - len(val) + 2
		// Avoid trailing whitespace when Notes is empty.
		if i == last-1 && cols[last] == "" {
			break
		}
		b.WriteString(strings.Repeat(" ", pad))
	}
	b.WriteByte('\n')
}

func formatAmount(v *uint64, unit string) string {
	if v == nil {
		return "n/a"
	}
	if unit == "bytes" {
		return FormatBytes(*v)
	}
	return fmt.Sprintf("%d", *v)
}

func formatPercent(p *float64) string {
	if p == nil {
		return "n/a"
	}
	return fmt.Sprintf("%.1f%%", *p)
}

// FormatBytes renders bytes as B or KiB..EiB with one decimal, rounded down.
func FormatBytes(b uint64) string {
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
	floored := math.Floor(val*10) / 10
	return fmt.Sprintf("%.1f %s", floored, units[idx])
}
