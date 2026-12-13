// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reset

import (
	"context"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bds421/rho-kit/resilience/v2/retry"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/demo"
)

func TestTheDemoRoleNeedsDemoMode(t *testing.T) {
	if _, err := New(module.CommandCore{}, demo.DefaultSettings); err == nil || !strings.Contains(err.Error(), "DEMO_MODE=true") {
		t.Errorf("the demo role outside demo mode: %v", err)
	}
}

// The seed reaches the public host at DEMO_API_ADDR and verifies the
// public host's certificate against DEMO_API_CA_FILE.
func TestTheDemoSeedReachesTheAPIAtItsAddress(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Host))
	}))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	core := module.CommandCore{Demo: &identity.DemoSettings{Language: "en"}}
	r, err := New(core, demo.Settings{APIAddr: server.Listener.Addr().String(), APICAFile: ca})
	if err != nil {
		t.Fatal(err)
	}
	// httptest's certificate names example.com.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/api/v1/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("status %d", res.StatusCode)
	}
}

// A reset that cannot seed still deletes the personas' keys.
func TestTheKeysGoWhenTheSeedFails(t *testing.T) {
	deleted := false
	core := module.CommandCore{
		Logger: slog.New(slog.DiscardHandler), PublicURL: "https://127.0.0.1:1", Demo: &identity.DemoSettings{Language: "en"},
		ResetDemo: func(context.Context) error { return nil },
		PersonaKeys: func(context.Context, time.Time) ([]visitors.DemoCredential, func(context.Context) error, error) {
			return nil, func(context.Context) error { deleted = true; return nil }, nil
		},
	}
	r, err := New(core, demo.DefaultSettings)
	if err != nil {
		t.Fatal(err)
	}
	r.backoff = time.Millisecond
	if err := r.Once(t.Context()); err == nil || !deleted {
		t.Errorf("reset = %v, keys deleted %v", err, deleted)
	}
}

// The seed is tried again with a doubling wait until it succeeds or the
// attempts are spent.
func TestTheSeedIsTriedAgain(t *testing.T) {
	tries, failures := 0, 0
	err := retry.DoWith(t.Context(), retries(3, time.Millisecond, func(error) { failures++ }), func(context.Context) error {
		tries++
		if tries < 3 {
			return errors.New("api not ready")
		}
		return nil
	})
	if err != nil || tries != 3 || failures != 2 {
		t.Errorf("retry = %v after %d tries, %d failures", err, tries, failures)
	}
	tries = 0
	err = retry.DoWith(t.Context(), retries(2, time.Millisecond, func(error) {}), func(context.Context) error { tries++; return errors.New("down") })
	if err == nil || tries != 2 {
		t.Errorf("retry = %v after %d tries", err, tries)
	}
}
