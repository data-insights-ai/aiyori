// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Command realtimeevents writes the list of the server's realtime events
// for the web app (go generate in internal/checks).
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/data-insights-ai/aiyori/internal/checks"
)

func main() {
	root := flag.String("root", ".", "the repository root")
	out := flag.String("out", "", "the file to write, relative to the root")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "usage: realtimeevents -root <dir> -out <file>")
		os.Exit(2)
	}
	if err := write(*root, *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func write(dir, out string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }() // read only until the write below
	events, err := checks.ServerEvents(root)
	if err != nil {
		return err
	}
	return root.WriteFile(out, []byte(checks.EventsTS(events)), 0o644)
}
