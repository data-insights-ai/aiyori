// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/push"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// harness is the module's harness with the push part on its service.
type harness struct {
	*deliverytest.Harness
	t       *testing.T
	service *push.Service
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t}
	h.Harness = deliverytest.NewHarness(t, func(s *delivery.Service) { h.service = push.NewService(s) })
	h.Hear = func(ctx context.Context, event notify.EventType, payload []byte) error {
		return h.service.Hears()[string(event)](ctx, payload)
	}
	return h
}

func TestEveryTextIsInEveryLanguage(t *testing.T) { deliverytest.CheckTexts(t, push.Texts) }
