// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
)

// hostsCases are what a hosts.Store holds of the internal hosts.
var hostsCases = cases{
	{"an entry is kept once, listed by host and port and removed", hostEntries},
	{"a failed transaction keeps no entry", hostTransaction},
}

func hostEntries(t *testing.T, s Store) {
	ctx := t.Context()
	ada := uuid.NewV7()
	for _, h := range []hosts.Host{
		{Name: "ci.internal", Port: 8443, CreatedBy: ada, CreatedAt: At(1)},
		{Name: "ci.internal", Port: 443, CreatedBy: ada, CreatedAt: At(1)},
		{Name: "build.internal", Port: 443, CreatedBy: ada, CreatedAt: At(1)},
	} {
		if err := s.InsertHost(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.InsertHost(ctx, hosts.Host{Name: "ci.internal", Port: 8443, CreatedBy: uuid.NewV7(), CreatedAt: At(60)}); err != nil {
		t.Errorf("allowed twice: %v", err)
	}
	if h := Must(s.Host(ctx, "ci.internal", 8443))(t); h.CreatedBy != ada || !h.CreatedAt.Equal(At(1)) {
		t.Errorf("the first allowance stays: %+v", h)
	}
	all := Must(s.Hosts(ctx))(t)
	if len(all) != 3 || all[0].Name != "build.internal" || all[1].Port != 443 || all[2].Port != 8443 {
		t.Errorf("by host and port: %+v", all)
	}
	if err := s.DeleteHost(ctx, "ci.internal", 8443); err != nil {
		t.Fatal(err)
	}
	_, err := s.Host(ctx, "ci.internal", 8443)
	NotFound(t, "a removed host", err)
	NotFound(t, "removed twice", s.DeleteHost(ctx, "ci.internal", 8443))
}

func hostTransaction(t *testing.T, s Store) {
	ctx := t.Context()
	boom := errors.New("boom")
	err := s.InTx(ctx, func(ctx context.Context, tx identity.Store) error {
		own, ok := tx.(hosts.Store)
		if !ok {
			return errors.New("the transaction keeps no hosts")
		}
		if err := own.InsertHost(ctx, hosts.Host{Name: "ci.internal", Port: 443, CreatedBy: uuid.NewV7(), CreatedAt: At(1)}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	_, err = s.Host(ctx, "ci.internal", 443)
	NotFound(t, "the failed transaction's host", err)
}
