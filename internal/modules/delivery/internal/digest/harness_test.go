// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/digest"
)

// harness is the module's harness with the digest part on its service.
type harness struct {
	*deliverytest.Harness
	t       *testing.T
	service *digest.Service
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t}
	h.Harness = deliverytest.NewHarness(t, func(s *delivery.Service) { h.service = digest.NewService(s) })
	return h
}

// sendConfirmations runs the jobs of the confirmations queued, as the
// queue's worker does, and returns what they answered.
func (h *harness) sendConfirmations(o *deliverytest.Outside) error {
	h.t.Helper()
	var errs []error
	for _, id := range o.Confirming() {
		errs = append(errs, h.service.SendConfirmation(h.t.Context(), id))
	}
	return errors.Join(errs...)
}
