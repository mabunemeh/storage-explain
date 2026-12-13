package mountinfo

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Entry represents a single parsed line from /proc/<pid>/mountinfo.
type Entry struct {
	MountID        int
	ParentID       int
	Major          int
	Minor          int
	Root           string
	MountPoint     string
	MountOptions   []string
	OptionalFields []string
	FSType         string
	Source         string
	SuperOptions   []string
}

// IsReadOnly reports whether either the per-mount options or filesystem superblock
// options include the read-only ("ro") flag.
func (e Entry) IsReadOnly() bool {
	return hasOption(e.MountOptions, "ro") || hasOption(e.SuperOptions, "ro")
}

// HasOption reports whether either MountOptions or SuperOptions contains opt.
func (e Entry) HasOption(opt string) bool {
	return hasOption(e.MountOptions, opt) || hasOption(e.SuperOptions, opt)
}

func hasOption(opts []string, target string) bool {
	for _, o := range opts {
		if o == target {
			return true
		}
	}
	return false
}

// ReadFromRoot reads mountinfo from a live system (root == "") or an offline
// snapshot / host root directory (e.g. --root /host or --root testdata/hosts/x).
// Under a custom root it checks <root>/proc/self/mountinfo first, falling back
// to <root>/proc/1/mountinfo (useful inside container/oc debug node /host mounts).
func ReadFromRoot(root string) ([]Entry, error) {
	candidates := []string{"/proc/self/mountinfo"}
	if root != "" {
		candidates = []string{
			filepath.Join(root, "proc", "self", "mountinfo"),
			filepath.Join(root, "proc", "1", "mountinfo"),
		}
	}

	var lastErr error
	for _, p := range candidates {
		f, err := os.Open(p)
		if err != nil {
			lastErr = err
			continue
		}
		entries, parseErr := Parse(f)
		_ = f.Close()
		if parseErr != nil {
			return nil, fmt.Errorf("parse %s: %w", p, parseErr)
		}
		return entries, nil
	}
	return nil, fmt.Errorf("read mountinfo: %w", lastErr)
}

// Parse parses Linux /proc/<pid>/mountinfo lines from r.
func Parse(r io.Reader) ([]Entry, error) {
	var entries []Entry
	scanner := bufio.NewScanner(r)
	// Support long kubelet/overlay mount lines without hitting the 64 KiB token limit.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		entry, err := ParseLine(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNum, err)
		}
		entries = append(entries, entry)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}

// ParseLine parses a single line of /proc/<pid>/mountinfo per proc(5):
// mountID parentID major:minor root mountPoint mountOptions [optional...] - fsType source superOptions
func ParseLine(line string) (Entry, error) {
	fields := strings.Split(line, " ")
	sepIdx := -1
	for i, f := range fields {
		if f == "-" {
			sepIdx = i
			break
		}
	}
	if sepIdx < 6 {
		return Entry{}, errors.New("missing '-' separator or too few pre-separator fields")
	}
	if len(fields) < sepIdx+4 {
		return Entry{}, errors.New("too few post-separator fields")
	}

	mountID, err := strconv.Atoi(fields[0])
	if err != nil {
		return Entry{}, fmt.Errorf("invalid mount ID %q: %w", fields[0], err)
	}
	parentID, err := strconv.Atoi(fields[1])
	if err != nil {
		return Entry{}, fmt.Errorf("invalid parent ID %q: %w", fields[1], err)
	}

	majStr, minStr, ok := strings.Cut(fields[2], ":")
	if !ok {
		return Entry{}, fmt.Errorf("invalid major:minor %q", fields[2])
	}
	major, err := strconv.Atoi(majStr)
	if err != nil {
		return Entry{}, fmt.Errorf("invalid major %q: %w", majStr, err)
	}
	minor, err := strconv.Atoi(minStr)
	if err != nil {
		return Entry{}, fmt.Errorf("invalid minor %q: %w", minStr, err)
	}

	var optional []string
	if sepIdx > 6 {
		optional = make([]string, 0, sepIdx-6)
		for _, opt := range fields[6:sepIdx] {
			if opt != "" {
				optional = append(optional, opt)
			}
		}
	}

	// Post-separator fields: fsType, mountSource, superOptions.
	// In rare cases where superOptions was split or empty, join remainder safely.
	fsType := unescapeOctal(fields[sepIdx+1])
	source := unescapeOctal(fields[sepIdx+2])
	superRaw := strings.Join(fields[sepIdx+3:], " ")

	return Entry{
		MountID:        mountID,
		ParentID:       parentID,
		Major:          major,
		Minor:          minor,
		Root:           unescapeOctal(fields[3]),
		MountPoint:     path.Clean(unescapeOctal(fields[4])),
		MountOptions:   splitOptions(fields[5]),
		OptionalFields: optional,
		FSType:         fsType,
		Source:         source,
		SuperOptions:   splitOptions(superRaw),
	}, nil
}

// ResolvePath finds the active mount entry covering targetPath using
// longest-prefix path matching. When multiple mounts share the exact same
// mount point (overmounts), the later entry in mountinfo wins.
func ResolvePath(entries []Entry, targetPath string) (Entry, bool) {
	if targetPath == "" {
		return Entry{}, false
	}
	cleanTarget := path.Clean(targetPath)
	if !strings.HasPrefix(cleanTarget, "/") {
		cleanTarget = "/" + cleanTarget
	}

	var best Entry
	bestLen := -1
	for _, e := range entries {
		mp := path.Clean(e.MountPoint)
		if !isPathUnder(cleanTarget, mp) {
			continue
		}
		// >= ensures a later overmount at the exact same mountpoint wins.
		if len(mp) >= bestLen {
			best = e
			bestLen = len(mp)
		}
	}
	if bestLen < 0 {
		return Entry{}, false
	}
	return best, true
}

func isPathUnder(target, mountPoint string) bool {
	if mountPoint == "/" {
		return strings.HasPrefix(target, "/")
	}
	if target == mountPoint {
		return true
	}
	return strings.HasPrefix(target, mountPoint+"/")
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

// unescapeOctal decodes Linux kernel mountinfo \NNN octal escapes (e.g. \040 -> space).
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
