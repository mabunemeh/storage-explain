package deletedfds

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/mabunemeh/storage-explain/internal/model"
)

// Target identifies the mount/filesystem to match open-but-deleted files against.
type Target struct {
	MountPoint string
	MountID    int
	Major      int
	Minor      int
}

// FixtureData is the portable JSON format read from <root>/deleted_fds.json
// for offline host fixtures.
type FixtureData struct {
	UnreadablePIDs int            `json:"unreadable_pids"`
	Files          []FixtureEntry `json:"files"`
}

// FixtureEntry describes one open-but-deleted file descriptor in a fixture.
type FixtureEntry struct {
	PID       int    `json:"pid"`
	Comm      string `json:"comm"`
	FD        string `json:"fd,omitempty"`
	Path      string `json:"path"`
	SizeBytes uint64 `json:"size_bytes"`
	Major     int    `json:"major"`
	Minor     int    `json:"minor"`
	MountID   int    `json:"mnt_id"`
	Inode     uint64 `json:"ino,omitempty"`
}

// Scan finds open-but-deleted files holding space on target.
// When root != "" and <root>/deleted_fds.json exists, it loads that fixture.
// Otherwise it scans <root>/proc/<pid>/fd (or /proc/<pid>/fd when root == "").
func Scan(root string, target Target) model.DeletedFDsInfo {
	if root != "" {
		fixturePath := filepath.Join(root, "deleted_fds.json")
		raw, err := os.ReadFile(fixturePath)
		if err == nil {
			var fx FixtureData
			if err := json.Unmarshal(raw, &fx); err != nil {
				return model.DeletedFDsInfo{
					Status: "source_error",
					Reason: fmt.Sprintf("parse %s: %v", filepath.ToSlash(fixturePath), err),
				}
			}
			return aggregateFixture(fx, target)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return model.DeletedFDsInfo{
				Status: "source_error",
				Reason: fmt.Sprintf("read %s: %v", filepath.ToSlash(fixturePath), err),
			}
		}
	}

	procDir := "/proc"
	if root != "" {
		procDir = filepath.Join(root, "proc")
	}
	return scanProc(procDir, target)
}

type fdMatch struct {
	pid       int
	comm      string
	path      string
	sizeBytes uint64
	inodeKey  string // empty if inode unknown
}

func aggregateFixture(fx FixtureData, target Target) model.DeletedFDsInfo {
	var matches []fdMatch
	for _, e := range fx.Files {
		if !matchesTarget(e.Major, e.Minor, e.MountID, e.Path, target) {
			continue
		}
		inoKey := ""
		if e.Inode > 0 {
			inoKey = fmt.Sprintf("%d:%d:%d", e.Major, e.Minor, e.Inode)
		}
		matches = append(matches, fdMatch{
			pid:       e.PID,
			comm:      e.Comm,
			path:      cleanDeletedPath(e.Path),
			sizeBytes: e.SizeBytes,
			inodeKey:  inoKey,
		})
	}
	return summarizeMatches(matches, fx.UnreadablePIDs)
}

func matchesTarget(major, minor, mntID int, filePath string, target Target) bool {
	if target.MountID > 0 && mntID > 0 && mntID == target.MountID {
		return true
	}
	if target.Major > 0 && major > 0 && major == target.Major && minor == target.Minor {
		return true
	}
	// Fallback when device numbers are unavailable (e.g. major 0 tmpfs): match path prefix.
	if target.Major == 0 && target.MountPoint != "" && filePath != "" {
		cleanP := path.Clean(cleanDeletedPath(filePath))
		cleanMP := path.Clean(target.MountPoint)
		if cleanMP == "/" {
			return strings.HasPrefix(cleanP, "/")
		}
		return cleanP == cleanMP || strings.HasPrefix(cleanP, cleanMP+"/")
	}
	return false
}

func summarizeMatches(matches []fdMatch, unreadable int) model.DeletedFDsInfo {
	type procAcc struct {
		pid         int
		comm        string
		fileCount   int
		bytes       uint64
		seenIno     map[string]bool
		largestPath string
		largestSize uint64
	}

	byPID := make(map[int]*procAcc)
	globalSeenIno := make(map[string]bool)
	var totalBytes uint64
	totalFiles := 0

	for _, m := range matches {
		// Deduplicate shared open FDs pointing to the exact same unlinked inode.
		if m.inodeKey != "" {
			if !globalSeenIno[m.inodeKey] {
				globalSeenIno[m.inodeKey] = true
				totalBytes += m.sizeBytes
				totalFiles++
			}
		} else {
			totalBytes += m.sizeBytes
			totalFiles++
		}

		acc, ok := byPID[m.pid]
		if !ok {
			acc = &procAcc{
				pid:     m.pid,
				comm:    m.comm,
				seenIno: make(map[string]bool),
			}
			byPID[m.pid] = acc
		}
		if acc.comm == "" {
			acc.comm = m.comm
		}

		countForProc := true
		if m.inodeKey != "" {
			if acc.seenIno[m.inodeKey] {
				countForProc = false
			} else {
				acc.seenIno[m.inodeKey] = true
			}
		}
		if countForProc {
			acc.fileCount++
			acc.bytes += m.sizeBytes
		}
		if acc.largestPath == "" || m.sizeBytes > acc.largestSize {
			acc.largestPath = m.path
			acc.largestSize = m.sizeBytes
		}
	}

	procs := make([]model.DeletedFDProcess, 0, len(byPID))
	for _, acc := range byPID {
		comm := acc.comm
		if comm == "" {
			comm = "unknown"
		}
		procs = append(procs, model.DeletedFDProcess{
			PID:       acc.pid,
			Comm:      comm,
			FileCount: acc.fileCount,
			Bytes:     acc.bytes,
			Sample:    acc.largestPath,
		})
	}

	sort.Slice(procs, func(i, j int) bool {
		if procs[i].Bytes != procs[j].Bytes {
			return procs[i].Bytes > procs[j].Bytes
		}
		return procs[i].PID < procs[j].PID
	})

	return model.DeletedFDsInfo{
		Status:         "ok",
		TotalFiles:     totalFiles,
		TotalBytes:     totalBytes,
		UnreadablePIDs: unreadable,
		Processes:      procs,
	}
}

func cleanDeletedPath(p string) string {
	return strings.TrimSuffix(strings.TrimSpace(p), " (deleted)")
}

func parseFDInfoMountID(p string) int {
	raw, err := os.ReadFile(p)
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "mnt_id:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "mnt_id:"))
			if n, err := strconv.Atoi(val); err == nil {
				return n
			}
		}
	}
	return 0
}
