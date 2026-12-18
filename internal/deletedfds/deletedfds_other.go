//go:build !linux

package deletedfds

import "github.com/mabunemeh/storage-explain/internal/model"

func scanProc(_ string, _ Target) model.DeletedFDsInfo {
	return model.DeletedFDsInfo{
		Status: "source_error",
		Reason: "live /proc/<pid>/fd scanning is only supported on Linux (use --root with deleted_fds.json)",
	}
}
