package statfs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFixtureReader(t *testing.T) {
	dir := t.TempDir()
	fixture := `{
  "/var/data": {
    "block_size": 4096,
    "blocks": 1000,
    "bfree": 200,
    "bavail": 150,
    "files": 5000,
    "ffree": 4000
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "statfs.json"), []byte(fixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	r := NewReader(dir)
	st, err := r.Read("/var/data/")
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if st.BlockSize != 4096 || st.Blocks != 1000 || st.Bavail != 150 || st.Files != 5000 {
		t.Fatalf("unexpected stats: %+v", st)
	}

	if _, err := r.Read("/missing"); err == nil {
		t.Fatalf("expected error for missing mount in statfs.json")
	}
}
