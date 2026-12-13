//go:build linux

package statfs

import (
	"fmt"
	"syscall"
)

func statfsPath(p string) (Stats, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(p, &st); err != nil {
		return Stats{}, fmt.Errorf("statfs %s: %w", p, err)
	}
	blockSize := uint64(st.Bsize)
	if st.Frsize > 0 {
		blockSize = uint64(st.Frsize)
	}
	return Stats{
		BlockSize: blockSize,
		Blocks:    st.Blocks,
		Bfree:     st.Bfree,
		Bavail:    st.Bavail,
		Files:     st.Files,
		Ffree:     st.Ffree,
	}, nil
}
