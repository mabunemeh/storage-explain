package deletedfds

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func TestScanFixtureDeduplicatesSharedInode(t *testing.T) {
	root := t.TempDir()
	fixture := `{
  "unreadable_pids": 3,
  "files": [
    {"pid": 18422, "comm": "postgres", "fd": "7", "path": "/var/lib/postgresql/data/pg_wal/0001 (deleted)", "size_bytes": 3221225472, "major": 252, "minor": 0, "mnt_id": 118, "ino": 5001},
    {"pid": 18423, "comm": "postgres", "fd": "7", "path": "/var/lib/postgresql/data/pg_wal/0001 (deleted)", "size_bytes": 3221225472, "major": 252, "minor": 0, "mnt_id": 118, "ino": 5001},
    {"pid": 18422, "comm": "postgres", "fd": "9", "path": "/var/lib/postgresql/data/base/tmp.log (deleted)", "size_bytes": 1073741824, "major": 252, "minor": 0, "mnt_id": 118, "ino": 5002},
    {"pid": 999, "comm": "other", "fd": "4", "path": "/other/file (deleted)", "size_bytes": 999999, "major": 8, "minor": 1, "mnt_id": 29, "ino": 8001}
  ]
}`
	if err := os.WriteFile(filepath.Join(root, "deleted_fds.json"), []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	got := Scan(root, Target{MountPoint: "/var/lib/kubelet/pods/x/mount", MountID: 118, Major: 252, Minor: 0})
	if got.Status != "ok" {
		t.Fatalf("status = %q (%s), want ok", got.Status, got.Reason)
	}
	// Shared inode 5001 is counted once in global TotalFiles/TotalBytes!
	wantTotal := uint64(3221225472 + 1073741824)
	if got.TotalFiles != 2 || got.TotalBytes != wantTotal {
		t.Fatalf("got (%d files, %d bytes), want (2 files, %d bytes)", got.TotalFiles, got.TotalBytes, wantTotal)
	}
	if got.UnreadablePIDs != 3 {
		t.Fatalf("UnreadablePIDs = %d, want 3", got.UnreadablePIDs)
	}
	if len(got.Processes) != 2 || got.Processes[0].PID != 18422 || got.Processes[1].PID != 18423 {
		t.Fatalf("unexpected processes order: %+v", got.Processes)
	}
}

func TestScanLiveLinuxUnlinkedFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("live /proc scan test requires Linux")
	}

	f, err := os.CreateTemp("", "storage-explain-deleted-test-*")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	defer f.Close()

	payload := make([]byte, 64*1024)
	if _, err := f.Write(payload); err != nil {
		t.Fatalf("write payload: %v", err)
	}
	if err := f.Sync(); err != nil {
		t.Fatalf("sync: %v", err)
	}

	var st syscall.Stat_t
	if err := syscall.Fstat(int(f.Fd()), &st); err != nil {
		t.Fatalf("fstat: %v", err)
	}
	maj := int(majorDev(uint64(st.Dev)))
	min := int(minorDev(uint64(st.Dev)))

	// Unlink while keeping the file descriptor open.
	if err := os.Remove(f.Name()); err != nil {
		t.Fatalf("remove temp file: %v", err)
	}

	got := Scan("", Target{MountPoint: filepath.Dir(f.Name()), Major: maj, Minor: min})
	if got.Status != "ok" {
		t.Fatalf("live scan failed: %+v", got)
	}

	myPID := os.Getpid()
	found := false
	for _, p := range got.Processes {
		if p.PID == myPID && p.Bytes >= 64*1024 {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected live scan to find unlinked file held by pid %d, got %+v", myPID, got)
	}
}
