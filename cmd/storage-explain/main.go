package main

import (
	"os"

	"github.com/mabunemeh/storage-explain/internal/cli"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "0.6.0-dev"

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr, version))
}
