package fstab

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mabunemeh/storage-explain/internal/model"
	"github.com/mabunemeh/storage-explain/internal/mountinfo"
)

// Entry represents one parsed record from /etc/fstab.
type Entry struct {
	Source     string
	MountPoint string
	FSType     string
	Options    []string
}

// pseudoFSTypes are kernel/runtime filesystems that are normally mounted without /etc/fstab.
var pseudoFSTypes = map[string]bool{
	"autofs":     true,
	"bpf":        true,
	"cgroup":     true,
	"cgroup2":    true,
	"configfs":   true,
	"debugfs":    true,
	"devpts":     true,
	"devtmpfs":   true,
	"efivarfs":   true,
	"fusectl":    true,
	"hugetlbfs":  true,
	"mqueue":     true,
	"overlay":    true,
	"proc":       true,
	"pstore":     true,
	"rpc_pipefs": true,
	"securityfs": true,
	"selinuxfs":  true,
	"sysfs":      true,
	"tmpfs":      true,
	"tracefs":    true,
}

// notableOptions are fstab mount options whose absence from live mountinfo
// represents meaningful runtime drift (excluding meta/boot-only options like
// defaults, nofail, noauto, _netdev, x-systemd.*).
var notableOptions = map[string]bool{
	"noexec":     true,
	"nosuid":     true,
	"nodev":      true,
	"noatime":    true,
	"nodiratime": true,
	"sync":       true,
	"dirsync":    true,
}

// Inspect compares a live mountinfo entry against /etc/fstab under root
// (or live /etc/fstab when root == "").
func Inspect(root string, m mountinfo.Entry, isKubeletMount bool) model.FstabInfo {
	if isKubeletMount {
		return model.FstabInfo{
			Status: "not_applicable",
			Reason: "kubelet-managed mount is not configured via /etc/fstab",
		}
	}

	fstabPath := "/etc/fstab"
	if root != "" {
		fstabPath = filepath.Join(root, "etc", "fstab")
	}

	f, err := os.Open(fstabPath)
	if err != nil {
		if pseudoFSTypes[m.FSType] {
			return model.FstabInfo{
				Status: "not_applicable",
				Reason: fmt.Sprintf("runtime %s mount is not managed via /etc/fstab", m.FSType),
			}
		}
		return model.FstabInfo{
			Status: "source_error",
			Reason: fmt.Sprintf("read %s: %v", filepath.ToSlash(fstabPath), err),
		}
	}
	entries, parseErr := Parse(f)
	_ = f.Close()
	if parseErr != nil {
		return model.FstabInfo{
			Status: "source_error",
			Reason: fmt.Sprintf("parse %s: %v", filepath.ToSlash(fstabPath), parseErr),
		}
	}

	cleanMP := path.Clean(m.MountPoint)
	var matched *Entry
	for i := range entries {
		if entries[i].MountPoint == cleanMP {
			matched = &entries[i]
		}
	}

	if matched == nil {
		if pseudoFSTypes[m.FSType] {
			return model.FstabInfo{
				Status: "not_applicable",
				Reason: fmt.Sprintf("runtime %s mount is not managed via /etc/fstab", m.FSType),
			}
		}
		return model.FstabInfo{
			Status: "absent",
			Reason: fmt.Sprintf("mount point %s is not listed in /etc/fstab", cleanMP),
			LiveRO: m.IsReadOnly(),
		}
	}

	configuredRO := hasOpt(matched.Options, "ro")
	liveRO := m.IsReadOnly()
	var drift []string

	if !configuredRO && liveRO {
		drift = append(drift, "configured rw in /etc/fstab, currently mounted ro")
	} else if configuredRO && !liveRO {
		drift = append(drift, "configured ro in /etc/fstab, currently mounted rw")
	}

	if matched.FSType != "" && matched.FSType != "auto" && matched.FSType != m.FSType {
		drift = append(drift, fmt.Sprintf("configured fs_type %s in /etc/fstab, live mount is %s", matched.FSType, m.FSType))
	}

	var missingOpts []string
	for _, opt := range matched.Options {
		if notableOptions[opt] && !m.HasOption(opt) {
			missingOpts = append(missingOpts, opt)
		}
	}
	if len(missingOpts) > 0 {
		sort.Strings(missingOpts)
		drift = append(drift, fmt.Sprintf("fstab options missing from live mount: %s", strings.Join(missingOpts, ", ")))
	}

	return model.FstabInfo{
		Status:       "matched",
		Source:       matched.Source,
		FSType:       matched.FSType,
		Options:      matched.Options,
		ConfiguredRO: configuredRO,
		LiveRO:       liveRO,
		Drift:        drift,
	}
}

// Parse parses /etc/fstab records from r.
func Parse(r io.Reader) ([]Entry, error) {
	var out []Entry
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		mp := path.Clean(unescapeOctal(fields[1]))
		if mp == "none" || mp == "swap" || fields[2] == "swap" {
			continue
		}
		opts := splitOptions(fields[3])
		out = append(out, Entry{
			Source:     unescapeOctal(fields[0]),
			MountPoint: mp,
			FSType:     fields[2],
			Options:    opts,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func hasOpt(opts []string, target string) bool {
	for _, o := range opts {
		if o == target {
			return true
		}
	}
	return false
}

func splitOptions(raw string) []string {
	if raw == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func unescapeOctal(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isOctal(s[i+1]) && isOctal(s[i+2]) && isOctal(s[i+3]) {
			v := (s[i+1]-'0')*64 + (s[i+2]-'0')*8 + (s[i+3] - '0')
			b.WriteByte(v)
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isOctal(c byte) bool {
	return c >= '0' && c <= '7'
}
