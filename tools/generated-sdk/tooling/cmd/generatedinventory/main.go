package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/generatedinventory"
)

func main() {
	mode := flag.String("mode", "check", "check or update")
	repoRoot := flag.String("repo-root", "", "repository root")
	flag.Parse()
	if *repoRoot == "" {
		// Best-effort diagnostic before exiting with non-zero status.
		_, _ = fmt.Fprintln(os.Stderr, "-repo-root is required")
		os.Exit(2)
	}
	if err := generatedinventory.Run(*repoRoot, *mode); err != nil {
		// Best-effort diagnostic before exiting with non-zero status.
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
