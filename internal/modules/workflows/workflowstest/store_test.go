// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	workflowstest.StoreContract(t, func(*testing.T) workflows.Store { return &workflowstest.Store{} })
}

func TestTheFakeHoldsTheRunStoreContract(t *testing.T) {
	workflowstest.RunStoreContract(t, func(*testing.T) (workflows.Store, func() []uuid.UUID) {
		s := &workflowstest.Store{}
		return s, s.Enqueued
	})
}
