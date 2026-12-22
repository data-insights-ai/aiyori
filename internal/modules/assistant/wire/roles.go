// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/docker"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/proxy"
)

// sandboxProxy runs the proxy of internet sandboxes (docs/explanation/agent-tools.md) on
// SANDBOX_PROXY_ADDR until it is stopped. PUBLIC_URL is Aiyori's own
// address, which no sandbox reaches but a run's tunnel whose credential
// verifies with SANDBOX_PROXY_SECRET (proxy.Dialers, AllowOwn).
// Sandboxes speak plain HTTP to it: they hold no certificate, and what
// they send is theirs.
func sandboxProxy(logger *slog.Logger) error {
	public, own, err := proxy.Dialers(config.Get("PUBLIC_URL", ""), nil, proxy.OwnRanges...)
	if err != nil {
		return err
	}
	p := proxy.New(public, logger)
	if secret := config.MustGetSecret("SANDBOX_PROXY_SECRET", ""); secret != "" && own != nil {
		p.AllowOwn(own, proxy.NewSigner([]byte(secret)))
	}
	return listen(logger, "sandbox proxy", config.Get("SANDBOX_PROXY_ADDR", ":3128"), p)
}

// dockerProxy runs the Docker API as OpenSandbox's servers may use it
// (docs/explanation/agent-tools.md) on DOCKER_PROXY_ADDR until it is stopped: DOCKER_PROXY_CLIENTS
// names each server's address and its sandboxes' network
// (address=network, comma-separated), DOCKER_PROXY_IMAGES the images a
// sandbox may run, DOCKER_PROXY_RUNTIME their runtime and
// DOCKER_PROXY_MAX_* the most one container may have, a skill's most by
// default and the servers' pids_limit; DOCKER_PROXY_MAX_STORAGE_MIB, unset
// by default, its writable layer where Docker can bound it (overlay2 on
// xfs with pquota). The servers speak
// plain HTTP to it on a network only they and the proxy join, as Docker's
// clients do.
func dockerProxy(logger *slog.Logger) error {
	clients, err := dockerClients(config.Get("DOCKER_PROXY_CLIENTS", ""))
	if err != nil {
		return err
	}
	images := module.List(config.Get("DOCKER_PROXY_IMAGES", ""))
	if len(images) == 0 {
		return redact.Safe("DOCKER_PROXY_IMAGES: required")
	}
	var env module.Env
	maxMemory := env.PositiveInt("DOCKER_PROXY_MAX_MEMORY_MIB", runs.MaxResources.MemoryMiB)
	maxCPU := env.PositiveInt("DOCKER_PROXY_MAX_CPU_MILLIS", runs.MaxResources.CPUMillis)
	maxPids := env.PositiveInt("DOCKER_PROXY_MAX_PIDS", 256)
	maxStorage := env.Int("DOCKER_PROXY_MAX_STORAGE_MIB", 0)
	if maxStorage < 0 {
		env.Fail(redact.Safe("DOCKER_PROXY_MAX_STORAGE_MIB must not be negative"))
	}
	if err := env.Err(); err != nil {
		return err
	}
	p := docker.New(docker.Config{
		Socket: config.Get("DOCKER_PROXY_SOCKET", "/var/run/docker.sock"), Clients: clients,
		Runtime: config.Get("DOCKER_PROXY_RUNTIME", "runsc"), Images: images,
		MaxMemory: int64(maxMemory) << 20, MaxNanoCPUs: int64(maxCPU) * 1e6, MaxPids: int64(maxPids),
		MaxStorage: int64(maxStorage) << 20,
	}, logger)
	return listen(logger, "docker proxy", config.Get("DOCKER_PROXY_ADDR", ":2375"), p)
}

// dockerClients reads address=network pairs.
func dockerClients(v string) (map[netip.Addr]string, error) {
	out := map[netip.Addr]string{}
	for i, pair := range module.List(v) {
		addr, network, ok := strings.Cut(pair, "=")
		ip, err := netip.ParseAddr(strings.TrimSpace(addr))
		if !ok || err != nil || strings.TrimSpace(network) == "" {
			return nil, redact.Safef("DOCKER_PROXY_CLIENTS: item %d is not address=network", i+1)
		}
		out[ip] = strings.TrimSpace(network)
	}
	if len(out) == 0 {
		return nil, redact.Safe("DOCKER_PROXY_CLIENTS: required")
	}
	return out, nil
}

// listen serves handler on addr until SIGINT or SIGTERM.
func listen(logger *slog.Logger, name, addr string, handler http.Handler) error {
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	logger.Info(name+" listening", slog.String("addr", addr))
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
