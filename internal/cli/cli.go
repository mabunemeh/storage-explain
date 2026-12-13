package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/mabunemeh/storage-explain/internal/inspect"
	"github.com/mabunemeh/storage-explain/internal/render"
)

const (
	ExitOK                = 0
	ExitWarn              = 1
	ExitUsage             = 2
	ExitNothingReportable = 3
	ExitWriteError        = 4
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
	case "version", "--version", "-V":
		if _, err := fmt.Fprintf(stdout, "storage-explain %s\n", version); err != nil {
			return ExitWriteError
		}
		return ExitOK
	case "help", "-h", "--help":
		if len(args) > 1 && args[1] == "show" {
			printShowUsage(stdout)
			return ExitOK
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
  show <path>   Explain mount, capacity ceilings, and storage findings for a path
  version       Print version information
  help          Show help

Run "storage-explain show --help" for command flags.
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
