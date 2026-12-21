package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mabunemeh/storage-explain/internal/model"
)

var updateGolden = flag.Bool("update", false, "update golden fixture files")

func TestHostsFixtures(t *testing.T) {
	hostsDir := filepath.Join("testdata", "hosts")
	entries, err := os.ReadDir(hostsDir)
	if err != nil {
		t.Fatalf("read hosts dir: %v", err)
	}
	if len(entries) == 0 {
		t.Fatalf("no host fixtures found in %s", hostsDir)
	}

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		t.Run(name, func(t *testing.T) {
			caseDir := filepath.Join(hostsDir, name)
			targetBytes, err := os.ReadFile(filepath.Join(caseDir, "target.txt"))
			if err != nil {
				t.Fatalf("read target.txt: %v", err)
			}
			target := strings.TrimSpace(string(targetBytes))

			var stdout, stderr bytes.Buffer
			code := Run([]string{"show", target, "--root", caseDir, "--json"}, &stdout, &stderr, "test")

			if stderr.Len() > 0 {
				t.Fatalf("unexpected stderr: %s", stderr.String())
			}

			goldenJSONPath := filepath.Join(caseDir, "golden.json")
			goldenExitPath := filepath.Join(caseDir, "golden.exit")

			if *updateGolden {
				if err := os.WriteFile(goldenJSONPath, stdout.Bytes(), 0o644); err != nil {
					t.Fatalf("write golden.json: %v", err)
				}
				if err := os.WriteFile(goldenExitPath, []byte(strconv.Itoa(code)+"\n"), 0o644); err != nil {
					t.Fatalf("write golden.exit: %v", err)
				}
				return
			}

			wantExitBytes, err := os.ReadFile(goldenExitPath)
			if err != nil {
				t.Fatalf("read golden.exit: %v (run with -update to generate)", err)
			}
			wantCode, err := strconv.Atoi(strings.TrimSpace(string(wantExitBytes)))
			if err != nil {
				t.Fatalf("parse golden.exit: %v", err)
			}
			if code != wantCode {
				t.Errorf("exit code = %d, want %d", code, wantCode)
			}

			wantJSON, err := os.ReadFile(goldenJSONPath)
			if err != nil {
				t.Fatalf("read golden.json: %v (run with -update to generate)", err)
			}
			if stdout.String() != string(wantJSON) {
				t.Errorf("JSON mismatch:\ngot:\n%s\nwant:\n%s", stdout.String(), string(wantJSON))
			}

			// Verify table rendering also succeeds with the same exit code.
			var tableOut, tableErr bytes.Buffer
			tableCode := Run([]string{"show", target, "--root", caseDir, "--wide"}, &tableOut, &tableErr, "test")
			if tableCode != wantCode {
				t.Errorf("table exit code = %d, want %d", tableCode, wantCode)
			}
			if !strings.Contains(tableOut.String(), "storage-explain") {
				t.Errorf("expected table header in output:\n%s", tableOut.String())
			}
		})
	}
}

func TestClusterFixtures(t *testing.T) {
	clusterDir := filepath.Join("testdata", "cluster")
	entries, err := os.ReadDir(clusterDir)
	if err != nil {
		t.Fatalf("read cluster dir: %v", err)
	}
	if len(entries) == 0 {
		t.Fatalf("no cluster fixtures found in %s", clusterDir)
	}

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		t.Run(name, func(t *testing.T) {
			caseDir := filepath.Join(clusterDir, name)
			argsBytes, err := os.ReadFile(filepath.Join(caseDir, "args.txt"))
			if err != nil {
				t.Fatalf("read args.txt: %v", err)
			}
			baseArgs := strings.Fields(strings.TrimSpace(string(argsBytes)))

			jsonArgs := append(append([]string{}, baseArgs...), "--root", caseDir, "--json")
			var stdout, stderr bytes.Buffer
			code := Run(jsonArgs, &stdout, &stderr, "test")
			if stderr.Len() > 0 {
				t.Fatalf("unexpected stderr: %s", stderr.String())
			}

			goldenJSONPath := filepath.Join(caseDir, "golden.json")
			goldenExitPath := filepath.Join(caseDir, "golden.exit")

			if *updateGolden {
				if err := os.WriteFile(goldenJSONPath, stdout.Bytes(), 0o644); err != nil {
					t.Fatalf("write golden.json: %v", err)
				}
				if err := os.WriteFile(goldenExitPath, []byte(strconv.Itoa(code)+"\n"), 0o644); err != nil {
					t.Fatalf("write golden.exit: %v", err)
				}
				return
			}

			wantExitBytes, err := os.ReadFile(goldenExitPath)
			if err != nil {
				t.Fatalf("read golden.exit: %v (run with -update to generate)", err)
			}
			wantCode, err := strconv.Atoi(strings.TrimSpace(string(wantExitBytes)))
			if err != nil {
				t.Fatalf("parse golden.exit: %v", err)
			}
			if code != wantCode {
				t.Errorf("exit code = %d, want %d", code, wantCode)
			}

			wantJSON, err := os.ReadFile(goldenJSONPath)
			if err != nil {
				t.Fatalf("read golden.json: %v (run with -update to generate)", err)
			}
			if stdout.String() != string(wantJSON) {
				t.Errorf("JSON mismatch:\ngot:\n%s\nwant:\n%s", stdout.String(), string(wantJSON))
			}

			// Verify table rendering succeeds with the same exit code.
			tableArgs := append(append([]string{}, baseArgs...), "--root", caseDir)
			var tableOut, tableErr bytes.Buffer
			tableCode := Run(tableArgs, &tableOut, &tableErr, "test")
			if tableCode != wantCode {
				t.Errorf("table exit code = %d, want %d", tableCode, wantCode)
			}
			if !strings.Contains(tableOut.String(), "storage-explain ") {
				t.Errorf("expected cluster header in output:\n%s", tableOut.String())
			}
		})
	}
}

func TestClusterCLIUsageAndExitCodes(t *testing.T) {
	t.Run("pvc missing arg", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := Run([]string{"pvc"}, &out, &errBuf, "0.4.0"); code != ExitUsage {
			t.Fatalf("got %d, want %d", code, ExitUsage)
		}
	})

	t.Run("pv missing arg", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := Run([]string{"pv"}, &out, &errBuf, "0.4.0"); code != ExitUsage {
			t.Fatalf("got %d, want %d", code, ExitUsage)
		}
	})

	t.Run("unsupported kube-client", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := Run([]string{"pvc", "data", "--kube-client", "helm"}, &out, &errBuf, "0.4.0"); code != ExitUsage {
			t.Fatalf("got %d, want %d", code, ExitUsage)
		}
	})

	t.Run("missing pvc under root returns ExitNothingReportable", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := Run([]string{"pvc", "-n", "prod", "missing", "--root", t.TempDir()}, &out, &errBuf, "0.4.0"); code != ExitNothingReportable {
			t.Fatalf("got %d, want %d", code, ExitNothingReportable)
		}
		if out.Len() != 0 {
			t.Fatalf("expected empty stdout, got %q", out.String())
		}
	})
}

func TestAllFixtures(t *testing.T) {
	allDir := filepath.Join("testdata", "all")
	entries, err := os.ReadDir(allDir)
	if err != nil {
		t.Fatalf("read all dir: %v", err)
	}
	if len(entries) == 0 {
		t.Fatalf("no all fixtures found in %s", allDir)
	}

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		t.Run(name, func(t *testing.T) {
			caseDir := filepath.Join(allDir, name)
			argsBytes, err := os.ReadFile(filepath.Join(caseDir, "args.txt"))
			if err != nil {
				t.Fatalf("read args.txt: %v", err)
			}
			baseArgs := strings.Fields(strings.TrimSpace(string(argsBytes)))

			jsonArgs := append(append([]string{}, baseArgs...), "--root", caseDir, "--json")
			var stdout, stderr bytes.Buffer
			code := Run(jsonArgs, &stdout, &stderr, "test")
			if stderr.Len() > 0 {
				t.Fatalf("unexpected stderr: %s", stderr.String())
			}

			goldenJSONPath := filepath.Join(caseDir, "golden.json")
			goldenExitPath := filepath.Join(caseDir, "golden.exit")

			if *updateGolden {
				if err := os.WriteFile(goldenJSONPath, stdout.Bytes(), 0o644); err != nil {
					t.Fatalf("write golden.json: %v", err)
				}
				if err := os.WriteFile(goldenExitPath, []byte(strconv.Itoa(code)+"\n"), 0o644); err != nil {
					t.Fatalf("write golden.exit: %v", err)
				}
				return
			}

			wantExitBytes, err := os.ReadFile(goldenExitPath)
			if err != nil {
				t.Fatalf("read golden.exit: %v (run with -update to generate)", err)
			}
			wantCode, err := strconv.Atoi(strings.TrimSpace(string(wantExitBytes)))
			if err != nil {
				t.Fatalf("parse golden.exit: %v", err)
			}
			if code != wantCode {
				t.Errorf("exit code = %d, want %d", code, wantCode)
			}

			wantJSON, err := os.ReadFile(goldenJSONPath)
			if err != nil {
				t.Fatalf("read golden.json: %v (run with -update to generate)", err)
			}
			if stdout.String() != string(wantJSON) {
				t.Errorf("JSON mismatch:\ngot:\n%s\nwant:\n%s", stdout.String(), string(wantJSON))
			}

			tableArgs := append(append([]string{}, baseArgs...), "--root", caseDir, "--wide")
			var tableOut, tableErr bytes.Buffer
			tableCode := Run(tableArgs, &tableOut, &tableErr, "test")
			if tableCode != wantCode {
				t.Errorf("table exit code = %d, want %d", tableCode, wantCode)
			}
			if !strings.Contains(tableOut.String(), "storage-explain all") {
				t.Errorf("expected all header in output:\n%s", tableOut.String())
			}
		})
	}
}

func TestAllCLIUsageAndExitCodes(t *testing.T) {
	t.Run("all unexpected positional arg", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := Run([]string{"all", "/extra"}, &out, &errBuf, "0.6.0"); code != ExitUsage {
			t.Fatalf("got %d, want %d", code, ExitUsage)
		}
	})

	t.Run("all --kubelet on host with no kubelet mounts returns ExitNothingReportable", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		caseDir := filepath.Join("testdata", "hosts", "healthy_ext4")
		if code := Run([]string{"all", "--kubelet", "--root", caseDir}, &out, &errBuf, "0.6.0"); code != ExitNothingReportable {
			t.Fatalf("got %d, want %d", code, ExitNothingReportable)
		}
		if out.Len() != 0 {
			t.Fatalf("expected empty stdout, got %q", out.String())
		}
	})
}

func TestCLIUsageAndExitCodes(t *testing.T) {
	t.Run("no args", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := Run(nil, &out, &errBuf, "0.1.0"); code != ExitUsage {
			t.Fatalf("got %d, want %d", code, ExitUsage)
		}
	})

	t.Run("unknown command", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := Run([]string{"bogus"}, &out, &errBuf, "0.1.0"); code != ExitUsage {
			t.Fatalf("got %d, want %d", code, ExitUsage)
		}
	})

	t.Run("invalid warn", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := Run([]string{"show", "/", "--warn", "101"}, &out, &errBuf, "0.1.0"); code != ExitUsage {
			t.Fatalf("got %d, want %d", code, ExitUsage)
		}
	})

	t.Run("version", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := Run([]string{"version"}, &out, &errBuf, "0.1.0"); code != ExitOK {
			t.Fatalf("got %d, want %d", code, ExitOK)
		}
		if strings.TrimSpace(out.String()) != "storage-explain 0.1.0" {
			t.Fatalf("unexpected version output %q", out.String())
		}
	})

	t.Run("nothing reportable leaves stdout empty", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		emptyRoot := t.TempDir()
		if code := Run([]string{"show", "/var", "--root", emptyRoot}, &out, &errBuf, "0.1.0"); code != ExitNothingReportable {
			t.Fatalf("got %d, want %d", code, ExitNothingReportable)
		}
		if out.Len() != 0 {
			t.Fatalf("expected empty stdout on ExitNothingReportable, got %q", out.String())
		}
	})

	t.Run("write error wins over warn", func(t *testing.T) {
		var errBuf bytes.Buffer
		caseDir := filepath.Join("testdata", "hosts", "inode_exhausted")
		code := Run([]string{"show", "/var/lib/app", "--root", caseDir, "--json"}, failingWriter{}, &errBuf, "0.1.0")
		if code != ExitWriteError {
			t.Fatalf("got %d, want %d", code, ExitWriteError)
		}
	})

	t.Run("flags work both before and after path", func(t *testing.T) {
		caseDir := filepath.Join("testdata", "hosts", "healthy_ext4")
		var out1, out2, err1, err2 bytes.Buffer
		c1 := Run([]string{"show", "--json", "--warn", "90", "--root", caseDir, "/var/lib/app"}, &out1, &err1, "0.1.0")
		c2 := Run([]string{"show", "/var/lib/app", "--root", caseDir, "--warn", "90", "--json"}, &out2, &err2, "0.1.0")
		if c1 != ExitOK || c2 != ExitOK {
			t.Fatalf("codes = (%d, %d), want (0, 0)", c1, c2)
		}
		if out1.String() != out2.String() {
			t.Fatalf("output differed based on flag order")
		}
		var rep model.Report
		if err := json.Unmarshal(out1.Bytes(), &rep); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		if rep.WarnPercent != 90 {
			t.Fatalf("WarnPercent = %d, want 90", rep.WarnPercent)
		}
	})
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken pipe")
}
