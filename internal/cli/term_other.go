//go:build !linux

package cli

import "io"

func terminalWidth(_ io.Writer) int {
	return 0
}
