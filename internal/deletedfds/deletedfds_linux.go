//go:build linux

package deletedfds

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/mabunemeh/storage-explain/internal/model"
)

func scanProc(procDir string, target Target) model.DeletedFDsInfo {
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return model.DeletedFDsInfo{
			Status: "source_error",
			Reason: fmt.Sprintf("read %s: %v", filepath.ToSlash(procDir), err),
		}
	}

	var matches []fdMatch
	unreadable := 0

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}

		pidDir := filepath.Join(procDir, e.Name())
		fdDir := filepath.Join(pidDir, "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue // process exited during scan
			}
			unreadable++
			continue
		}

		var comm string
		commLoaded := false

		for _, fdEntry := range fds {
			fdPath := filepath.Join(fdDir, fdEntry.Name())
			linkTarget, err := os.Readlink(fdPath)
			if err != nil {
				continue
			}
			if !strings.HasSuffix(linkTarget, " (deleted)") {
				continue
			}
			if !strings.HasPrefix(linkTarget, "/") {
				continue // skip memfd:, anon_inode:, etc.
			}

			var st syscall.Stat_t
			if err := syscall.Stat(fdPath, &st); err != nil {
				continue
			}
			// Only regular files hold reclaimable file space.
			if (st.Mode & syscall.S_IFMT) != syscall.S_IFREG {
				continue
			}

			devMajor := int(majorDev(uint64(st.Dev)))
			devMinor := int(minorDev(uint64(st.Dev)))
			mntID := parseFDInfoMountID(filepath.Join(pidDir, "fdinfo", fdEntry.Name()))

			if !matchesTarget(devMajor, devMinor, mntID, linkTarget, target) {
				continue
			}

			var sizeBytes uint64
			if st.Blocks > 0 {
				sizeBytes = uint64(st.Blocks) * 512
			} else if st.Size > 0 {
				sizeBytes = uint64(st.Size)
			}

			if !commLoaded {
				commLoaded = true
				if rawComm, err := os.ReadFile(filepath.Join(pidDir, "comm")); err == nil {
					comm = strings.TrimSpace(string(rawComm))
				}
			}

			matches = append(matches, fdMatch{
				pid:       pid,
				comm:      comm,
				path:      cleanDeletedPath(linkTarget),
				sizeBytes: sizeBytes,
				inodeKey:  fmt.Sprintf("%d:%d:%d", devMajor, devMinor, st.Ino),
			})
		}
	}

	return summarizeMatches(matches, unreadable)
}

// Linux dev_t encoding (bits 8..19 and 32..63 = major; bits 0..7 and 20..31 = minor).
func majorDev(dev uint64) uint32 {
	return uint32(((dev >> 8) & 0xfff) | ((dev >> 32) &^ 0xfff))
}

func minorDev(dev uint64) uint32 {
	return uint32((dev & 0xff) | ((dev >> 12) &^ 0xff))
}
