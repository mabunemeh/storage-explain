package render

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/mabunemeh/storage-explain/internal/model"
)

// AllJSON renders an AllReport as indented, exact-integer JSON followed by a newline.
func AllJSON(w io.Writer, r model.AllReport) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(r)
}

// AllTable renders a ranked host-wide or kubelet triage table to w.
func AllTable(w io.Writer, r model.AllReport, opts TableOptions) error {
	var b strings.Builder

	if r.Mode == "kubelet" {
		b.WriteString("storage-explain all (kubelet)\n")
	} else {
		b.WriteString("storage-explain all\n")
	}
	b.WriteString(formatAllHeadline(r))
	b.WriteByte('\n')

	var headers []string
	if r.Mode == "kubelet" {
		headers = []string{"PV / Volume", "Plugin", "Driver / Backend", "Ceiling", "Used", "Headroom", "Status", "Notes"}
	} else {
		headers = []string{"Mount", "FS", "Device", "Ceiling", "Used", "Headroom", "Status", "Notes"}
	}

	rows := make([][]string, 0, len(r.Mounts))
	for _, m := range r.Mounts {
		ceiling := m.NearestCeiling
		if ceiling == "" {
			ceiling = "n/a"
		}
		if r.Mode == "kubelet" {
			rows = append(rows, []string{
				kubeletRowName(m),
				kubeletRowPlugin(m),
				kubeletRowBackend(m),
				ceiling,
				formatPercent(m.UsedPercent),
				formatAmount(m.Headroom, m.HeadroomUnit),
				string(m.Status),
				m.Notes,
			})
		} else {
			dev := m.RootDevice
			if dev == "" {
				dev = m.Source
			}
			rows = append(rows, []string{
				m.MountPoint,
				m.FSType,
				dev,
				ceiling,
				formatPercent(m.UsedPercent),
				formatAmount(m.Headroom, m.HeadroomUnit),
				string(m.Status),
				m.Notes,
			})
		}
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

	_, err := io.WriteString(w, b.String())
	return err
}

func formatAllHeadline(r model.AllReport) string {
	var head string
	if r.Summary.Nearest != nil && len(r.Mounts) > 0 {
		top := r.Mounts[0]
		if top.UsedPercent != nil {
			head = fmt.Sprintf("nearest ceiling: %s %.1f%% on %s", top.NearestCeiling, *top.UsedPercent, *r.Summary.Nearest)
		}
	}
	if head == "" {
		head = "nearest ceiling: none measured"
	}
	return fmt.Sprintf("%s (%d warned, %d unmeasured of %s)",
		head, r.Summary.Warned, r.Summary.Unmeasured, plural(r.Summary.Total, "mount", "mounts"))
}

func kubeletRowName(m model.MountTriageRow) string {
	if m.Kubernetes != nil {
		if m.Kubernetes.PVName != "" {
			return m.Kubernetes.PVName
		}
		if m.Kubernetes.VolumeName != "" {
			return m.Kubernetes.VolumeName
		}
	}
	return m.MountPoint
}

func kubeletRowPlugin(m model.MountTriageRow) string {
	if m.Kubernetes != nil && m.Kubernetes.VolumePlugin != "" {
		return m.Kubernetes.VolumePlugin
	}
	return "unknown"
}

func kubeletRowBackend(m model.MountTriageRow) string {
	if m.Kubernetes != nil {
		if m.Kubernetes.CSIDriver != "" {
			return m.Kubernetes.CSIDriver
		}
		if m.Kubernetes.VolumePlugin == "empty-dir" && m.Kubernetes.Medium != "" {
			return fmt.Sprintf("%s (%s)", m.FSType, m.Kubernetes.Medium)
		}
	}
	return m.FSType
}
