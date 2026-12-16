package render

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/mabunemeh/storage-explain/internal/model"
)

// ClusterJSON renders a ClusterReport as indented, exact-integer JSON followed by a newline.
func ClusterJSON(w io.Writer, r model.ClusterReport) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(r)
}

// ClusterTable renders a human-readable Kubernetes/OpenShift storage report to w.
func ClusterTable(w io.Writer, r model.ClusterReport) error {
	var b strings.Builder

	fmt.Fprintf(&b, "storage-explain %s\n", r.Kind)
	fmt.Fprintf(&b, "status: %s\n", formatClusterHeadline(r.Summary))
	fmt.Fprintf(&b, "source: %s\n", r.Source)
	b.WriteByte('\n')

	if r.PVC != nil {
		p := r.PVC
		name := p.Name
		if p.Namespace != "" {
			name = p.Namespace + "/" + p.Name
		}
		var meta []string
		if p.Phase != "" {
			meta = append(meta, p.Phase)
		}
		if p.Requested != "" && p.Capacity != "" && p.Requested != p.Capacity {
			meta = append(meta, fmt.Sprintf("requested %s, capacity %s", p.Requested, p.Capacity))
		} else if p.Capacity != "" {
			meta = append(meta, p.Capacity)
		} else if p.Requested != "" {
			meta = append(meta, "requested "+p.Requested)
		}
		if len(p.AccessModes) > 0 {
			meta = append(meta, shortAccessModes(p.AccessModes))
		}
		if p.VolumeMode != "" {
			meta = append(meta, p.VolumeMode)
		}
		fmt.Fprintf(&b, "pvc:          %s (%s)\n", name, strings.Join(meta, ", "))
	}

	if r.PV != nil {
		pv := r.PV
		var meta []string
		if pv.Phase != "" {
			meta = append(meta, pv.Phase)
		}
		if pv.Capacity != "" {
			meta = append(meta, pv.Capacity)
		}
		if pv.ReclaimPolicy != "" {
			meta = append(meta, "reclaim: "+pv.ReclaimPolicy)
		}
		fmt.Fprintf(&b, "pv:           %s (%s)\n", pv.Name, strings.Join(meta, ", "))

		if pv.CSI != nil {
			driver := pv.CSI.Driver
			if pv.CSI.DriverHint != "" {
				driver = fmt.Sprintf("%s (%s)", driver, pv.CSI.DriverHint)
			}
			fmt.Fprintf(&b, "csi:          %s\n", driver)
			if pv.CSI.VolumeHandle != "" {
				fmt.Fprintf(&b, "  handle:     %s\n", pv.CSI.VolumeHandle)
			}
			if pv.CSI.FSType != "" {
				fmt.Fprintf(&b, "  fs_type:    %s\n", pv.CSI.FSType)
			}
		} else if pv.BackendKind != "" {
			detail := pv.BackendKind
			if pv.LocalPath != "" {
				detail += " (" + pv.LocalPath + ")"
			} else if pv.NFSServer != "" {
				detail += fmt.Sprintf(" (%s:%s)", pv.NFSServer, pv.NFSPath)
			}
			fmt.Fprintf(&b, "backend:      %s\n", detail)
		}
	}

	if r.StorageClass != nil {
		sc := r.StorageClass
		exp := "no"
		if sc.AllowVolumeExpansion {
			exp = "yes"
		}
		meta := []string{"expandable: " + exp}
		if sc.VolumeBindingMode != "" {
			meta = append(meta, "binding: "+sc.VolumeBindingMode)
		}
		if sc.ReclaimPolicy != "" {
			meta = append(meta, "reclaim: "+sc.ReclaimPolicy)
		}
		fmt.Fprintf(&b, "storageclass: %s (%s)\n", sc.Name, strings.Join(meta, ", "))
	}

	if len(r.Attachments) > 0 {
		b.WriteString("\nattachments:\n")
		for _, a := range r.Attachments {
			line := fmt.Sprintf("  %s  node=%s  attached=%t", a.Name, a.NodeName, a.Attached)
			if a.Attacher != "" {
				line += "  attacher=" + a.Attacher
			}
			if a.AttachError != "" {
				line += "  attachError=" + a.AttachError
			}
			if a.DetachError != "" {
				line += "  detachError=" + a.DetachError
			}
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}

	if len(r.Pods) > 0 {
		b.WriteString("\npods:\n")
		for _, p := range r.Pods {
			name := p.Name
			if p.Namespace != "" {
				name = p.Namespace + "/" + p.Name
			}
			var meta []string
			if p.Phase != "" {
				meta = append(meta, p.Phase)
			}
			if p.NodeName != "" {
				meta = append(meta, "node="+p.NodeName)
			}
			mode := "rw"
			if p.ReadOnly {
				mode = "ro"
			}
			paths := "(unmounted)"
			if len(p.MountPaths) > 0 {
				paths = strings.Join(p.MountPaths, ", ") + " (" + mode + ")"
			}
			fmt.Fprintf(&b, "  %s (%s) -> %s\n", name, strings.Join(meta, ", "), paths)
		}
	}

	if len(r.SourceErrors) > 0 {
		b.WriteString("\nsource errors:\n")
		for _, se := range r.SourceErrors {
			fmt.Fprintf(&b, "  [%s] %s\n", se.Resource, se.Error)
		}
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

func formatClusterHeadline(s model.ClusterSummaryInfo) string {
	state := "ok"
	if s.HasWarnings {
		state = "warn"
	}
	var parts []string
	if s.Warnings > 0 {
		parts = append(parts, plural(s.Warnings, "warning", "warnings"))
	}
	if s.Infos > 0 {
		parts = append(parts, plural(s.Infos, "info", "infos"))
	}
	if s.SourceErrors > 0 {
		parts = append(parts, plural(s.SourceErrors, "source error", "source errors"))
	}
	if len(parts) == 0 {
		return state
	}
	return fmt.Sprintf("%s (%s)", state, strings.Join(parts, ", "))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func shortAccessModes(modes []string) string {
	short := make([]string, 0, len(modes))
	for _, m := range modes {
		switch m {
		case "ReadWriteOnce":
			short = append(short, "RWO")
		case "ReadOnlyMany":
			short = append(short, "ROX")
		case "ReadWriteMany":
			short = append(short, "RWX")
		case "ReadWriteOncePod":
			short = append(short, "RWOP")
		default:
			short = append(short, m)
		}
	}
	return strings.Join(short, "/")
}
