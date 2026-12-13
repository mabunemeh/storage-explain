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

	if len(r.Findings) > 0 {
		b.WriteString("\nfindings:\n")
		for _, f := range r.Findings {
			fmt.Fprintf(&b, "  [%s] %s\n", f.Severity, f.Message)
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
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
