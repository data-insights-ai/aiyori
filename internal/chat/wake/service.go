// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wake is how an assistant is woken without a person's new
// message: a follow-up, a task, an event rule, an answered form or a
// meeting opens its answer (Request), and a task's answer is opened
// ahead of its run. It builds on chat's kernel (chat.Kernel).
package wake

import "github.com/data-insights-ai/aiyori/internal/chat"

// Service is the wakes.
type Service struct {
	k     chat.Kernel
	store chat.Store
}

// New builds the wakes on chat's core and store.
func New(core *chat.Service, store chat.Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}
