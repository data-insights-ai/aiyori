// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hosts_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

func TestAdminsAllowAHostAndPortExactly(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	list := hosts.New(h.Service, h.Store)
	admin, member := h.As(h.Admin().Token), h.As(h.Member().Token)
	if _, err := list.Allow(member, "ci.internal:8443"); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	if _, err := list.List(member); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member's list: %v", err)
	}
	for _, bad := range []string{"ci.internal", "https://ci.internal:8443", "ci.internal:8443/path", "*.internal:80", "ci.internal:0", ""} {
		if _, err := list.Allow(admin, bad); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := list.Allow(admin, "CI.Internal.:8443"); err != nil {
		t.Fatal(err)
	}
	if e := log.Last(t); e.Action != audit.InternalHostAllowed || e.Target != "internal-hosts/ci.internal:8443" {
		t.Errorf("audit %+v", e)
	}
	if _, err := list.Allow(admin, "[fd12::1]:80"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		host string
		port int
		want bool
	}{{"ci.internal", 8443, true}, {"CI.INTERNAL", 8443, true}, {"ci.internal", 443, false}, {"x.ci.internal", 8443, false}, {"fd12::1", 80, true}} {
		got, err := list.HostAllowed(t.Context(), c.host, c.port)
		if err != nil || got != c.want {
			t.Errorf("%s:%d: %v, %v", c.host, c.port, got, err)
		}
	}
	all, err := list.List(admin)
	if err != nil || len(all) != 2 || all[0].Entry() != "ci.internal:8443" || all[1].Entry() != "[fd12::1]:80" {
		t.Errorf("the list: %+v, %v", all, err)
	}
	if err := list.Remove(admin, "ci.internal:8443"); err != nil {
		t.Fatal(err)
	}
	if e := log.Last(t); e.Action != audit.InternalHostRemoved {
		t.Errorf("audit %+v", e)
	}
	if got, _ := list.HostAllowed(t.Context(), "ci.internal", 8443); got {
		t.Error("removed host still allowed")
	}
	if err := list.Remove(admin, "ci.internal:8443"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}
}

// Every change reaches the admins' open lists.
func TestAChangeTellsTheAdmins(t *testing.T) {
	h := identitytest.NewStack(t)
	list := hosts.New(h.Service, h.Store)
	admin := h.Admin()
	if _, err := list.Allow(h.As(admin.Token), "ci.internal:8443"); err != nil {
		t.Fatal(err)
	}
	heard := 0
	for _, e := range h.Store.Events() {
		if e.Type == identity.HostsChanged && e.UserID == admin.User.ID {
			heard++
		}
	}
	if heard != 1 {
		t.Errorf("the admin heard %d changes", heard)
	}
}
