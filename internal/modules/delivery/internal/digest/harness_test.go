// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest_test

import (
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
