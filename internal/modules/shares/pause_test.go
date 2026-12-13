// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// A peer whose receiver is paused keeps the share's delivery and its
// attempts, tells the channel once that it waits, not at every pause, and
// a day later the delivery fails.
func TestAPausedPeerHoldsADeliveryForADay(t *testing.T) {
	s := shared(t, nil)
	s.a.sender.Answer = func(egress.Request) (egress.Response, error) { return egress.Response{}, egress.ErrReceiverDown }
	m := s.a.post(s.aCtx, s.aChan.ID, "while Beta is down")
	deliver(t, s.a, s.aChan.ID, m.ID)
	d := s.a.store.ShareDeliveries()[len(s.a.store.ShareDeliveries())-1]
	if d.Status != egress.DeliveryPending || d.Attempts != 0 || d.NextAttemptAt == nil {
		t.Fatalf("after the first pause %+v", d)
	}
	events := len(s.a.store.Events())
	s.a.now = *d.NextAttemptAt
	if _, err := s.a.service.DeliverDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	d = s.a.store.ShareDeliveries()[len(s.a.store.ShareDeliveries())-1]
	if d.Attempts != 0 || len(s.a.store.Events()) != events {
		t.Errorf("a second pause: %+v, %d events after %d", d, len(s.a.store.Events()), events)
	}
	s.a.now = d.CreatedAt.Add(egress.MaxPausedAge)
	if _, err := s.a.service.DeliverDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	d = s.a.store.ShareDeliveries()[len(s.a.store.ShareDeliveries())-1]
	if d.Status != egress.DeliveryFailed || len(s.a.store.Events()) == events {
		t.Errorf("a day later: %+v", d)
	}
}
