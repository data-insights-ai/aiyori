// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"time"

	jobqueue "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
	sandboxjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/jobs"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	assistantpostgres "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/opensandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/proxy"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/runfiles"
)

// defaultSandboxImage runs skills' scripts unless SANDBOX_IMAGE names
// another, pinned by digest (docs/reference/configuration.md).
const defaultSandboxImage = "python:3.13.17-slim-trixie@sha256:d98cc29d3266e535dd9da1099688d9cb3ca4753813571e071763d17725460962"

// defaultBrowserImage runs browsers unless BROWSER_IMAGE names another,
// pinned by digest: Playwright MCP 0.0.86 with Chromium, of 18 Nov 2026
// (docs/reference/configuration.md). docker-proxy must allow it.
const defaultBrowserImage = "mcr.microsoft.com/playwright/mcp:v0.0.86@sha256:2dfc17e08e8db54678ec965ce9ffb4100be0aa68135774d761bac9035ceb6668"

// sandboxConfig is where the work role runs skills' scripts: the
// OpenSandbox servers per network a skill may declare, each running one
// sandbox at a time on a network of its own, with the key of their
// network, the image, and the limits of admission (docs/explanation/agent-tools.md). A skill
// whose network has no server is never offered; with none, no script
// runs.
type sandboxConfig struct {
	servers opensandbox.Servers
	limits  sandbox.SandboxLimits
	// browser is the image and what one browser run needs (docs/explanation/agent-tools.md).
	browser runs.Browser
	// command is what one command needs (SANDBOX_COMMAND_*, docs/explanation/agent-tools.md#the-workspace).
	command runs.Resources
	// inputsURL is the api, which serves runs' input files and keys (docs/explanation/agent-tools.md).
	inputsURL string
	// proxySecret signs the sandbox-proxy credential of a run that may read
	// its channel (SANDBOX_PROXY_SECRET), shared with the proxy.
	proxySecret string
	// publicURL is where a script that may read its run's channel reaches
	// the API, through the internet proxy (PUBLIC_URL).
	publicURL string
}

// loadSandboxConfig reads SANDBOX_*: SANDBOX_URL lists the servers of
// offline sandboxes, SANDBOX_INTERNET_URL those of internet ones, and
// SANDBOX_INTERNET_PROXY the proxy each internet server's sandboxes
// reach, in the same order. Each server has its own API key
// (SANDBOX_API_KEY_<n>, SANDBOX_INTERNET_API_KEY_<n>, n from 1 in the
// list's order), so one server's key opens no other (docs/explanation/agent-tools.md).
func loadSandboxConfig(env *module.Env) sandboxConfig {
	c := sandboxConfig{servers: opensandbox.Servers{}, limits: sandbox.SandboxLimits{
		Capacity: runs.Resources{
			CPUMillis: env.PositiveInt("SANDBOX_CPU_MILLIS", 2000), MemoryMiB: env.PositiveInt("SANDBOX_MEMORY_MIB", 4096),
		},
		PerPerson:   env.PositiveInt("SANDBOX_RUNS_PER_PERSON", 2),
		PerChannel:  env.PositiveInt("SANDBOX_RUNS_PER_CHANNEL", 2),
		PerTemplate: env.PositiveInt("SANDBOX_RUNS_PER_SKILL", 2),
		MaxWait:     env.Duration("SANDBOX_MAX_WAIT", time.Hour),
	}}
	for network, prefix := range map[string]string{"offline": "SANDBOX_", "internet": "SANDBOX_INTERNET_"} {
		urls := env.List(prefix + "URL")
		var proxies []string
		if network == "internet" {
			// The internet sandboxes' only way out (docs/explanation/agent-tools.md); without it
			// they reach nothing, so each server needs its own. Without a
			// server they go unused: Compose names them whether or not the
			// sandbox profile runs.
			if proxies = env.List("SANDBOX_INTERNET_PROXY"); len(urls) > 0 && len(proxies) != len(urls) {
				env.Fail(redact.Safe("SANDBOX_INTERNET_PROXY: one proxy per server of SANDBOX_INTERNET_URL"))
				continue
			}
		}
		for i, serverURL := range urls {
			cfg := opensandbox.Config{
				URL: serverURL, Name: network + "-" + strconv.Itoa(i+1), APIKey: config.MustGetSecret(prefix+"API_KEY_"+strconv.Itoa(i+1), ""),
				Image: config.Get("SANDBOX_IMAGE", defaultSandboxImage),
			}
			if proxies != nil {
				cfg.Proxy = proxies[i]
			}
			client, err := opensandbox.New(cfg)
			if err != nil {
				env.Fail(err)
				continue
			}
			c.servers[network] = append(c.servers[network], client)
		}
	}
	c.limits.Servers = c.servers.Count()
	c.browser = runs.Browser{Image: config.Get("BROWSER_IMAGE", defaultBrowserImage), Resources: runs.Resources{
		CPUMillis: env.PositiveInt("BROWSER_CPU_MILLIS", 1000), MemoryMiB: env.PositiveInt("BROWSER_MEMORY_MIB", 1536),
		Timeout: env.Duration("BROWSER_TIMEOUT", 2*time.Minute),
	}}
	if err := checkBrowser(c.browser); err != nil {
		env.Fail(err)
	}
	c.command = runs.Resources{
		CPUMillis: env.PositiveInt("SANDBOX_COMMAND_CPU_MILLIS", 1000), MemoryMiB: env.PositiveInt("SANDBOX_COMMAND_MEMORY_MIB", 1024),
		Timeout: env.Duration("SANDBOX_COMMAND_TIMEOUT", 5*time.Minute),
	}
	if err := checkResources("SANDBOX_COMMAND_CPU_MILLIS, SANDBOX_COMMAND_MEMORY_MIB, SANDBOX_COMMAND_TIMEOUT", c.command); err != nil {
		env.Fail(err)
	}
	c.inputsURL = config.Get("SANDBOX_INPUTS_URL", "")
	c.proxySecret = config.MustGetSecret("SANDBOX_PROXY_SECRET", "")
	return c
}

// runs is the store of scripts' runs, nil without a sandbox: then no run
// is offered a script.
func (c sandboxConfig) runs(pool *pgxbackend.Pool, queue *jobQueue) sandbox.SandboxRuns {
	if len(c.servers) == 0 {
		return nil
	}
	return assistantpostgres.NewSandboxes(pool, queue)
}

// workers is how many runs the sandbox queue works at once: as many as
// the capacity admits of the smallest run, which admission bounds anyway.
func (c sandboxConfig) workers() int {
	return min(max(c.limits.Capacity.CPUMillis/runs.MinResources.CPUMillis, 1), 100)
}

// startScripts registers the worker of scripts' runs and the sweep that
// admits what fits, on registry; nothing without a sandbox.
func (c sandboxConfig) startScripts(registry *periodic.Registry, pool *pgxbackend.Pool, queue *jobQueue, chats chatParts,
	skillsOf runs.Skills, rules runs.Hooks, audits assistant.Audit, inputs *runfiles.Client,
	stops *admission.Stops, workspaces sandbox.Workspaces, maxWorkspace int64,
) {
	if len(c.servers) == 0 {
		return
	}
	runner := sandbox.NewScriptRunner(sandbox.ScriptRunnerPorts{
		Runs: assistantpostgres.NewSandboxes(pool, queue), Sandbox: c.servers, Skills: skillsOf, Chat: chats, Audit: audits, Inputs: fetcher(inputs),
		Outputs: sender(inputs), Browser: c.browser, Hooks: rules, Workspaces: workspaces, MaxWorkspace: maxWorkspace,
		Keys: runfiles.Keys(inputs), Proxy: c.proxyCredentials(), PublicURL: c.publicURL, Stops: stops,
	}, c.limits)
	registry.Queue(sandboxjobs.SandboxQueueName, c.workers())
	periodic.AddWorker(registry, sandboxjobs.NewSandboxWorker(runner))
	registry.Every(sandboxjobs.SandboxSweepName, jobqueue.SweepEvery, func(ctx context.Context) error {
		return runner.Sweep(ctx)
	})
}

// fetcher is c as the runner's port; none without an api to ask.
func fetcher(c *runfiles.Client) sandbox.InputFetcher {
	if c == nil {
		return nil
	}
	return c
}

// sender is c as the runner's port; none without an api to give to.
func sender(c *runfiles.Client) sandbox.OutputSender {
	if c == nil {
		return nil
	}
	return c
}

// checkBrowser refuses a browser image not pinned by digest, which
// docker-proxy would not run anyway, and resources outside a run's bounds.
func checkBrowser(b runs.Browser) error {
	if !pinned.MatchString(b.Image) {
		return redact.Safe("BROWSER_IMAGE is not pinned by its sha256 digest")
	}
	return checkResources("BROWSER_CPU_MILLIS, BROWSER_MEMORY_MIB, BROWSER_TIMEOUT", b.Resources)
}

// checkResources refuses what one run needs outside a run's bounds.
func checkResources(names string, r runs.Resources) error {
	lo, hi := runs.MinResources, runs.MaxResources
	switch {
	case r.CPUMillis < lo.CPUMillis || r.CPUMillis > hi.CPUMillis, r.MemoryMiB < lo.MemoryMiB || r.MemoryMiB > hi.MemoryMiB,
		r.Timeout < lo.Timeout || r.Timeout > hi.Timeout:
		return fmt.Errorf("%s: within %dm to %dm, %d to %d MiB, %s to %s", names,
			lo.CPUMillis, hi.CPUMillis, lo.MemoryMiB, hi.MemoryMiB, lo.Timeout, hi.Timeout)
	}
	return nil
}

// pinned is an image reference with its sha256 digest.
var pinned = regexp.MustCompile(`^[^@\s]+@sha256:[0-9a-f]{64}$`)

// proxyCredentials signs runs' sandbox-proxy credentials; none without a
// secret, and a run that may read its channel then fails.
func (c sandboxConfig) proxyCredentials() sandbox.ProxyCredentials {
	if c.proxySecret == "" {
		return nil
	}
	return proxy.NewSigner([]byte(c.proxySecret))
}
