// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/data-insights-ai/aiyori/internal/pki"
)

// certs issues the workload certificates of a plan and, with -every,
// keeps renewing them until it is stopped. Kubernetes deployments use
// cert-manager instead (docs/adr/0004-internal-mtls.md).
func certs(logger *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("certs", flag.ContinueOnError)
	planPath := fs.String("plan", "/etc/aiyori/certs.json", "the certificate plan")
	caDir := fs.String("ca-dir", "/ca", "directory of the internal CA (created when empty)")
	outDir := fs.String("out", "/certs", "directory that holds one subdirectory per workload")
	every := fs.Duration("every", 0, "check for renewal at this interval; 0 issues once and exits")
	if err := fs.Parse(args); err != nil {
		return err
	}
	plan, err := pki.LoadPlan(*planPath)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for {
		if err := syncCertificates(logger, plan, *caDir, *outDir); err != nil {
			return err
		}
		if *every <= 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(*every):
		}
	}
}

func syncCertificates(logger *slog.Logger, plan pki.Plan, caDir, outDir string) error {
	now := time.Now()
	ca, err := pki.LoadOrCreateAuthority(caDir, plan.TrustDomain, now)
	if err != nil {
		return fmt.Errorf("certificate authority: %w", err)
	}
	issued, err := ca.Sync(plan, outDir, now)
	if err != nil {
		return err
	}
	if len(issued) > 0 {
		logger.Info("issued workload certificates", slog.Any("workloads", issued))
	}
	return nil
}
