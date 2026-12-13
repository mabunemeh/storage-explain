package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mabunemeh/storage-explain/internal/model"
)

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		in   uint64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{1024 * 1024 * 1024, "1.0 GiB"},
		{10*1024*1024*1024 - 1, "9.9 GiB"},
	}
	for _, tc := range tests {
		if got := FormatBytes(tc.in); got != tc.want {
			t.Errorf("FormatBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTableAndJSON(t *testing.T) {
	lim := uint64(10 * 1024 * 1024 * 1024)
	use := uint64(9 * 1024 * 1024 * 1024)
	head := uint64(512 * 1024 * 1024)
	pct := 94.74
	nearest := "blocks"

	rep := model.Report{
		SchemaVersion: model.SchemaVersion,
		Target:        "/var/lib/data",
		WarnPercent:   85,
		Mount: model.MountInfo{
			MountID:      12,
			ParentID:     1,
			Major:        253,
			Minor:        16,
			Root:         "/",
			MountPoint:   "/var/lib/data",
			FSType:       "ext4",
			Source:       "/dev/vdb",
			MountOptions: []string{"rw"},
			SuperOptions: []string{"rw"},
		},
		Ceilings: []model.Ceiling{
			{
				Key:         "blocks",
				Name:        "blocks",
				Source:      "statfs",
				Limit:       &lim,
				Usage:       &use,
				Headroom:    &head,
				UsedPercent: &pct,
				Unit:        "bytes",
				Status:      model.StatusWarn,
				Notes:       "512.0 MiB reserved for root (non-root ceiling)",
			},
		},
		Findings: []model.Finding{
			{
				Code:     "ceiling.warn",
				Severity: model.SeverityWarn,
				Message:  "blocks usage 94.7% is at or above warn threshold 85%",
			},
		},
		Summary: model.Summary{
			Nearest:     &nearest,
			Total:       1,
			Warned:      1,
			HasWarnings: true,
		},
	}

	var buf bytes.Buffer
	if err := Table(&buf, rep, TableOptions{MaxWidth: 80}); err != nil {
		t.Fatalf("Table failed: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"nearest ceiling: blocks 94.7%",
		"mount:  /var/lib/data (ext4, /dev/vdb, rw, 253:16)",
		"notes truncated to fit 80 columns",
		"[warn] blocks usage 94.7%",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q:\n%s", want, out)
		}
	}

	var jbuf bytes.Buffer
	if err := JSON(&jbuf, rep); err != nil {
		t.Fatalf("JSON failed: %v", err)
	}
	var roundTrip model.Report
	if err := json.Unmarshal(jbuf.Bytes(), &roundTrip); err != nil {
		t.Fatalf("JSON output invalid: %v", err)
	}
	if roundTrip.SchemaVersion != model.SchemaVersion || roundTrip.Ceilings[0].Limit == nil || *roundTrip.Ceilings[0].Limit != lim {
		t.Fatalf("unexpected JSON round-trip: %+v", roundTrip)
	}
}
