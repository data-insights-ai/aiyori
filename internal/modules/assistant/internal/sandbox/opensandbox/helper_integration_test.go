// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package opensandbox_test

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/opensandbox"
)

// TestHelperRunsAScript is the client of deploy/compose's
// TestTheServerReachesDockerOnlyThroughItsProxy, run in a container on
// sandbox-control as the work role is: it waits for the server and runs a
// script with this client.
func TestHelperRunsAScript(t *testing.T) {
	server := os.Getenv("AIYORI_HELPER_SERVER")
	if server == "" {
		t.Skip("run by TestTheServerReachesDockerOnlyThroughItsProxy")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server+"/health", nil)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("the server did not start")
		case <-time.After(500 * time.Millisecond):
		}
	}
	c, err := opensandbox.New(opensandbox.Config{URL: server, Name: "offline-1", APIKey: os.Getenv("AIYORI_HELPER_KEY"), Image: os.Getenv("AIYORI_HELPER_IMAGE")})
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Run(ctx, sandbox.SandboxSpec{
		RunID: uuid.NewV7(), Files: []runs.SandboxFile{{Path: "run.sh", Content: []byte("echo hello from $(id -u)\n")}},
		Command: []string{"sh", "run.sh"}, Network: "offline", Resources: runs.Resources{CPUMillis: 500, MemoryMiB: 256, Timeout: 30 * time.Second},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("OUTPUT: %s (exit %d)", strings.TrimSpace(res.Output), res.ExitCode)
}
