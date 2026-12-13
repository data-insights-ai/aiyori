// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connections_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/googletest"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
)

func newConnections() (*connections.Service, *googletest.Connections) {
	kept := googletest.NewConnections()
	return connections.NewService(google.NewService(google.Ports{Connections: kept})), kept
}

// A person reads with the account they name that holds the access, their
// first that does otherwise, and is told which accounts they may name;
// without one, or with a grant Google refused, nothing is reached.
func TestAPersonReachesWithTheAccountTheyName(t *testing.T) {
	t.Parallel()
	s, kept := newConnections()
	ada := uuid.NewV7()
	if _, ok, err := s.ReachFor(t.Context(), ada, google.AccessDrive, ""); ok || err != nil {
		t.Errorf("without a connection: %v %v", ok, err)
	}
	kept.Connect(google.Connection{UserID: ada, Account: "ada@example.org"}, "access-1")
	second := kept.Connect(google.Connection{UserID: ada, Account: "ada@example.net", Access: []google.Access{google.AccessDrive}}, "access-2")
	if r, ok, err := s.ReachFor(t.Context(), ada, google.AccessDrive, ""); !ok || err != nil || r.Account != "ada@example.net" || r.Access != "access-2" {
		t.Errorf("the first that holds Drive: %+v %v %v", r, ok, err)
	}
	if r, ok, err := s.ReachFor(t.Context(), ada, google.AccessDrive, " ADA@Example.NET"); !ok || err != nil || r.Account != "ada@example.net" {
		t.Errorf("an account named in mixed case: %+v %v %v", r, ok, err)
	}
	if _, err := s.Connection(t.Context(), ada, "ada@example.org", google.AccessDrive); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("an account without the access: %v", err)
	}
	if _, ok, err := s.ReachLike(t.Context(), connections.Reach{Account: "ada@example.org"}, ada, google.AccessDrive); ok || err != nil {
		t.Errorf("the same account, which does not hold Drive: %v %v", ok, err)
	}
	kept.Refuse(second)
	if _, _, err := s.ReachFor(t.Context(), ada, google.AccessDrive, ""); !google.IsNotConnected(err) {
		t.Errorf("a refused grant: %v", err)
	}
}

// The module's round has the connectors module renew the grants.
func TestTheRoundRenewsTheGrants(t *testing.T) {
	t.Parallel()
	s, kept := newConnections()
	if err := s.RenewConnections(t.Context()); err != nil || kept.Renewed != 1 {
		t.Errorf("renewed %d times: %v", kept.Renewed, err)
	}
}
