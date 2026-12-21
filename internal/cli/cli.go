package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/mabunemeh/storage-explain/internal/inspect"
	"github.com/mabunemeh/storage-explain/internal/kubeclient"
	"github.com/mabunemeh/storage-explain/internal/kubeinspect"
	"github.com/mabunemeh/storage-explain/internal/model"
	"github.com/mabunemeh/storage-explain/internal/render"
)

const (
	ExitOK                = 0
	ExitWarn              = 1
	ExitUsage             = 2
	ExitNothingReportable = 3
	ExitWriteError        = 4

	clusterQueryTimeout = 15 * time.Second
)

// Run executes the storage-explain CLI and returns a process exit code.
func Run(args []string, stdout, stderr io.Writer, version string) int {
	if len(args) == 0 {
		printRootUsage(stderr)
		return ExitUsage
	}

	switch args[0] {
	case "show":
		return runShow(args[1:], stdout, stderr)
	case "all":
		return runAll(args[1:], stdout, stderr)
	case "pvc":
		return runCluster("pvc", args[1:], stdout, stderr)
	case "pv":
		return runCluster("pv", args[1:], stdout, stderr)
	case "version", "--version", "-V":
		if _, err := fmt.Fprintf(stdout, "storage-explain %s\n", version); err != nil {
			return ExitWriteError
		}
		return ExitOK
	case "help", "-h", "--help":
		if len(args) > 1 {
			switch args[1] {
			case "show":
				printShowUsage(stdout)
				return ExitOK
			case "all":
				printAllUsage(stdout)
				return ExitOK
			case "pvc":
				printPVCUsage(stdout)
				return ExitOK
			case "pv":
				printPVUsage(stdout)
				return ExitOK
			}
		}
		printRootUsage(stdout)
		return ExitOK
	default:
		fmt.Fprintf(stderr, "storage-explain: unknown command %q\n\n", args[0])
		printRootUsage(stderr)
		return ExitUsage
	}
}

func runShow(args []string, stdout, stderr io.Writer) int {
	var (
		rootPath string
		warnPct  int
		asJSON   bool
		wide     bool
	)

	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&rootPath, "root", "", "inspect an offline fixture root or host root (e.g. /host)")
	fs.IntVar(&warnPct, "warn", 85, "warning threshold percentage (1-100)")
	fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON with exact integers")
	fs.BoolVar(&wide, "wide", false, "do not truncate notes on a terminal")
	fs.Usage = func() { printShowUsage(stderr) }

	reordered, err := reorderFlags(args, map[string]bool{
		"root": true,
		"warn": true,
	})
	if err != nil {
		fmt.Fprintf(stderr, "storage-explain show: %v\n", err)
		return ExitUsage
	}

	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}

	pos := fs.Args()
	if len(pos) != 1 {
		fmt.Fprintf(stderr, "storage-explain show: expected exactly one <path> argument, got %d\n\n", len(pos))
		printShowUsage(stderr)
		return ExitUsage
	}
	if warnPct < 1 || warnPct > 100 {
		fmt.Fprintf(stderr, "storage-explain show: --warn must be between 1 and 100, got %d\n", warnPct)
		return ExitUsage
	}

	rep, err := inspect.Run(inspect.Options{
		Target:      pos[0],
		Root:        rootPath,
		WarnPercent: warnPct,
	})
	if err != nil {
		if errors.Is(err, inspect.ErrNothingReportable) {
			fmt.Fprintf(stderr, "storage-explain: %v\n", err)
			return ExitNothingReportable
		}
		fmt.Fprintf(stderr, "storage-explain: %v\n", err)
		return ExitUsage
	}

	if asJSON {
		if err := render.JSON(stdout, rep); err != nil {
			fmt.Fprintf(stderr, "storage-explain: write output: %v\n", err)
			return ExitWriteError
		}
	} else {
		opts := render.TableOptions{
			Wide:     wide,
			MaxWidth: terminalWidth(stdout),
		}
		if err := render.Table(stdout, rep, opts); err != nil {
			fmt.Fprintf(stderr, "storage-explain: write output: %v\n", err)
			return ExitWriteError
		}
	}

	if rep.Summary.HasWarnings {
		return ExitWarn
	}
	return ExitOK
}

func runAll(args []string, stdout, stderr io.Writer) int {
	var (
		rootPath    string
		warnPct     int
		kubeletOnly bool
		asJSON      bool
		wide        bool
	)

	fs := flag.NewFlagSet("all", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&rootPath, "root", "", "inspect an offline fixture root or host root (e.g. /host)")
	fs.IntVar(&warnPct, "warn", 85, "warning threshold percentage (1-100)")
	fs.BoolVar(&kubeletOnly, "kubelet", false, "only include kubelet pod/CSI mounts")
	fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON with exact integers")
	fs.BoolVar(&wide, "wide", false, "do not truncate notes on a terminal")
	fs.Usage = func() { printAllUsage(stderr) }

	reordered, err := reorderFlags(args, map[string]bool{
		"root": true,
		"warn": true,
	})
	if err != nil {
		fmt.Fprintf(stderr, "storage-explain all: %v\n", err)
		return ExitUsage
	}

	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}

	if len(fs.Args()) != 0 {
		fmt.Fprintf(stderr, "storage-explain all: unexpected positional arguments: %s\n\n", strings.Join(fs.Args(), " "))
		printAllUsage(stderr)
		return ExitUsage
	}
	if warnPct < 1 || warnPct > 100 {
		fmt.Fprintf(stderr, "storage-explain all: --warn must be between 1 and 100, got %d\n", warnPct)
		return ExitUsage
	}

	rep, err := inspect.RunAll(inspect.AllOptions{
		Root:        rootPath,
		WarnPercent: warnPct,
		KubeletOnly: kubeletOnly,
	})
	if err != nil {
		if errors.Is(err, inspect.ErrNothingReportable) {
			fmt.Fprintf(stderr, "storage-explain all: %v\n", err)
			return ExitNothingReportable
		}
		fmt.Fprintf(stderr, "storage-explain all: %v\n", err)
		return ExitUsage
	}

	if asJSON {
		if err := render.AllJSON(stdout, rep); err != nil {
			fmt.Fprintf(stderr, "storage-explain all: write output: %v\n", err)
			return ExitWriteError
		}
	} else {
		opts := render.TableOptions{
			Wide:     wide,
			MaxWidth: terminalWidth(stdout),
		}
		if err := render.AllTable(stdout, rep, opts); err != nil {
			fmt.Fprintf(stderr, "storage-explain all: write output: %v\n", err)
			return ExitWriteError
		}
	}

	if rep.Summary.HasWarnings {
		return ExitWarn
	}
	return ExitOK
}

func runCluster(kind string, args []string, stdout, stderr io.Writer) int {
	var (
		namespace  string
		rootPath   string
		kubeBin    string
		kubeCtx    string
		kubeconfig string
		asJSON     bool
	)

	fs := flag.NewFlagSet(kind, flag.ContinueOnError)
	fs.SetOutput(stderr)
	if kind == "pvc" {
		fs.StringVar(&namespace, "n", "", "Kubernetes/OpenShift namespace")
		fs.StringVar(&namespace, "namespace", "", "Kubernetes/OpenShift namespace")
	}
	fs.StringVar(&rootPath, "root", "", "inspect offline Kubernetes JSON fixtures under <dir>/k8s/")
	fs.StringVar(&kubeBin, "kube-client", "", "CLI client to use: oc or kubectl (auto-detected by default)")
	fs.StringVar(&kubeCtx, "context", "", "kubeconfig context override")
	fs.StringVar(&kubeconfig, "kubeconfig", "", "kubeconfig file path override")
	fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON with exact integers")
	fs.Usage = func() {
		if kind == "pvc" {
			printPVCUsage(stderr)
		} else {
			printPVUsage(stderr)
		}
	}

	valueFlags := map[string]bool{
		"root":        true,
		"kube-client": true,
		"context":     true,
		"kubeconfig":  true,
	}
	if kind == "pvc" {
		valueFlags["n"] = true
		valueFlags["namespace"] = true
	}

	reordered, err := reorderFlags(args, valueFlags)
	if err != nil {
		fmt.Fprintf(stderr, "storage-explain %s: %v\n", kind, err)
		return ExitUsage
	}

	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}

	pos := fs.Args()
	if len(pos) != 1 {
		fmt.Fprintf(stderr, "storage-explain %s: expected exactly one <%s-name> argument, got %d\n\n", kind, kind, len(pos))
		fs.Usage()
		return ExitUsage
	}

	client, err := kubeclient.New(kubeclient.Options{
		Root:       rootPath,
		KubeClient: kubeBin,
		Context:    kubeCtx,
		Kubeconfig: kubeconfig,
	})
	if err != nil {
		if strings.Contains(err.Error(), "unsupported --kube-client") {
			fmt.Fprintf(stderr, "storage-explain %s: %v\n", kind, err)
			return ExitUsage
		}
		fmt.Fprintf(stderr, "storage-explain %s: %v\n", kind, err)
		return ExitNothingReportable
	}

	ctx, cancel := context.WithTimeout(context.Background(), clusterQueryTimeout)
	defer cancel()

	var rep model.ClusterReport
	if kind == "pvc" {
		rep, err = kubeinspect.InspectPVC(ctx, client, namespace, pos[0])
	} else {
		rep, err = kubeinspect.InspectPV(ctx, client, pos[0])
	}
	if err != nil {
		if errors.Is(err, inspect.ErrNothingReportable) {
			fmt.Fprintf(stderr, "storage-explain %s: %v\n", kind, err)
			return ExitNothingReportable
		}
		fmt.Fprintf(stderr, "storage-explain %s: %v\n", kind, err)
		return ExitUsage
	}

	if asJSON {
		if err := render.ClusterJSON(stdout, rep); err != nil {
			fmt.Fprintf(stderr, "storage-explain %s: write output: %v\n", kind, err)
			return ExitWriteError
		}
	} else {
		if err := render.ClusterTable(stdout, rep); err != nil {
			fmt.Fprintf(stderr, "storage-explain %s: write output: %v\n", kind, err)
			return ExitWriteError
		}
	}

	if rep.Summary.HasWarnings {
		return ExitWarn
	}
	return ExitOK
}

// reorderFlags allows flags to appear before or after positional arguments
// (e.g. `storage-explain show /var --json`) while staying on Go stdlib flag.
func reorderFlags(args []string, valueFlags map[string]bool) ([]string, error) {
	var flagsOut, posOut []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posOut = append(posOut, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flagsOut = append(flagsOut, a)
			name := strings.TrimLeft(a, "-")
			if strings.Contains(name, "=") {
				continue
			}
			if valueFlags[name] {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				flagsOut = append(flagsOut, args[i])
			}
			continue
		}
		posOut = append(posOut, a)
	}
	return append(flagsOut, posOut...), nil
}

func printRootUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  storage-explain <command> [arguments]

Commands:
  show <path>                 Explain mount, ceilings, block stack, and kubelet CSI correlation
  all [--kubelet]             Rank all real mounts (or kubelet volumes) on a host by nearest ceiling
  pvc [-n <ns>] <name>        Explain a Kubernetes/OpenShift PVC -> PV -> StorageClass -> Pods
  pv <name>                   Explain a Kubernetes/OpenShift PV -> PVC -> StorageClass -> Pods
  version                     Print version information
  help                        Show help

Run "storage-explain <command> --help" for command flags.
`)
}

func printShowUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  storage-explain show <path> [flags]

Flags:
  --json         Output machine-readable JSON with exact integers
  --root <dir>   Inspect an offline fixture root or host root (e.g. /host)
  --warn <pct>   Warning threshold percentage, 1-100 (default 85)
  --wide         Do not truncate notes on a terminal

Exit codes:
  0  Report produced, no warnings triggered
  1  Report produced, ceiling at/above --warn or warning finding present
  2  Usage error
  3  Nothing reportable (target missing, mountinfo unreadable, or no mount match)
  4  Output write error
`)
}

func printAllUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  storage-explain all [flags]

Flags:
  --kubelet      Only include kubelet pod/CSI mounts
  --json         Output machine-readable JSON with exact integers
  --root <dir>   Inspect an offline fixture root or host root (e.g. /host)
  --warn <pct>   Warning threshold percentage, 1-100 (default 85)
  --wide         Do not truncate notes on a terminal

Exit codes:
  0  Report produced, no warnings triggered
  1  Report produced, one or more mounts have warnings
  2  Usage error
  3  Nothing reportable (mountinfo unreadable or no matching mounts)
  4  Output write error
`)
}

func printPVCUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  storage-explain pvc [-n <namespace>] <pvc-name> [flags]

Flags:
  -n, --namespace <ns>     Kubernetes/OpenShift namespace
  --kube-client <bin>      Use oc or kubectl (auto-detects oc, then kubectl)
  --context <ctx>          Kubeconfig context override
  --kubeconfig <path>      Kubeconfig file path override
  --root <dir>             Load offline JSON fixtures from <dir>/k8s/
  --json                   Output machine-readable JSON with exact integers

Exit codes:
  0  Report produced, no warnings triggered
  1  Report produced, warning findings present
  2  Usage error
  3  Nothing reportable (PVC not found or cluster client unavailable)
  4  Output write error
`)
}

func printPVUsage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  storage-explain pv <pv-name> [flags]

Flags:
  --kube-client <bin>      Use oc or kubectl (auto-detects oc, then kubectl)
  --context <ctx>          Kubeconfig context override
  --kubeconfig <path>      Kubeconfig file path override
  --root <dir>             Load offline JSON fixtures from <dir>/k8s/
  --json                   Output machine-readable JSON with exact integers

Exit codes:
  0  Report produced, no warnings triggered
  1  Report produced, warning findings present
  2  Usage error
  3  Nothing reportable (PV not found or cluster client unavailable)
  4  Output write error
`)
}
