//go:build !linux

package statfs

import "fmt"

func statfsPath(p string) (Stats, error) {
	return Stats{}, fmt.Errorf("live statfs on %q is only supported on Linux (use --root with statfs.json)", p)
}
