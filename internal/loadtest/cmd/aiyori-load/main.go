// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Command aiyori-load runs the load test against a running Aiyori (make
// load, docs/how-to/run-a-load-test.md).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/data-insights-ai/aiyori/internal/loadtest"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is the command with its exit code: 2 for a wrong flag.
func run(ctx context.Context, args []string, out, errs io.Writer) int {
	cfg, err := loadtest.Parse(args, errs)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintln(errs, err)
		return 2
	}
	if err := loadtest.Run(ctx, cfg, out); err != nil {
		_, _ = fmt.Fprintln(errs, err)
		return 1
	}
	return 0
}
