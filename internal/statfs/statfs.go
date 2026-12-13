package statfs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
)

// Stats holds exact filesystem block and inode statistics from statfs(2)
// or an offline fixture snapshot.
type Stats struct {
	BlockSize uint64 `json:"block_size"`
	Blocks    uint64 `json:"blocks"`
	Bfree     uint64 `json:"bfree"`
	Bavail    uint64 `json:"bavail"`
	Files     uint64 `json:"files"`
	Ffree     uint64 `json:"ffree"`
}

// Reader retrieves filesystem capacity statistics for a mount point.
type Reader interface {
	Read(mountPoint string) (Stats, error)
}

// NewReader returns a live statfs reader when root == "", or a fixture-aware
// reader when root != "". Under a custom root, it reads <root>/statfs.json if
// present; otherwise on Linux it falls back to live statfs on <root>/<mountPoint>
// (supporting container host mounts like `oc debug node` with `--root /host`).
func NewReader(root string) Reader {
	if root == "" {
		return liveReader{}
	}
	return rootReader{root: root}
}

type liveReader struct{}

func (liveReader) Read(mountPoint string) (Stats, error) {
	return statfsPath(mountPoint)
}

type rootReader struct {
	root string
}

func (r rootReader) Read(mountPoint string) (Stats, error) {
	fixturePath := filepath.Join(r.root, "statfs.json")
	data, err := os.ReadFile(fixturePath)
	if err == nil {
		var table map[string]Stats
		if err := json.Unmarshal(data, &table); err != nil {
			return Stats{}, fmt.Errorf("parse %s: %w", fixturePath, err)
		}
		cleanMP := path.Clean(mountPoint)
		if st, ok := table[cleanMP]; ok {
			return st, nil
		}
		return Stats{}, fmt.Errorf("no statfs entry for mount %q in %s", cleanMP, fixturePath)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Stats{}, fmt.Errorf("read %s: %w", fixturePath, err)
	}

	// No statfs.json fixture: try live statfs against <root>/<mountPoint>
	// (e.g., --root /host inside oc debug node).
	hostPath := filepath.Join(r.root, filepath.FromSlash(stringsTrimLeadingSlash(mountPoint)))
	return statfsPath(hostPath)
}

func stringsTrimLeadingSlash(p string) string {
	for len(p) > 0 && p[0] == '/' {
		p = p[1:]
	}
	return p
}
