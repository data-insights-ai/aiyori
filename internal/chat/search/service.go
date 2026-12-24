// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package search is chat's search: by words, with filters, over the
// messages the caller reads, and the workspace search that fuses it with
// the search by meaning over the vectors it keeps. It builds on chat's
// kernel (chat.Kernel).
package search

import (
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/concurrency"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Service is what the search does. Every method acts for the caller in
// the context (identity.PrincipalFrom).
type Service struct {
	k     chat.Kernel
	store Store
	namer Names
	// searches hold a slot per search running in the database
	// (WithMaxSearches), one per account.
	maxSearches int
	searches    *concurrency.KeyedSlots[uuid.UUID]
	// meaning answers the workspace search by meaning
	// (SetWorkspaceSearch); not found without it.
	meaning WorkspaceSearch
	// texts are the sources of texts outside messages (SetTexts), which one
	// search waits for at most textsTimeout.
	texts        func() []Texts
	textsTimeout time.Duration
}

// Option configures the service.
type Option func(*Service)

// New builds the search on chat's core and store.
func New(core *chat.Service, store Store, opts ...Option) *Service {
	s := &Service{
		k: core.Kernel(), store: store, maxSearches: DefaultMaxSearches, meaning: noWorkspaceSearch{},
		texts: func() []Texts { return nil }, textsTimeout: DefaultTextsTimeout,
	}
	for _, opt := range opts {
		opt(s)
	}
	s.searches = concurrency.NewKeyedSlots[uuid.UUID](max(s.maxSearches, 1), 1)
	return s
}

// Check reports a port the service needs that is unset; every role calls
// it before it serves. WorkspaceSearch is optional and defaults to a
// no-op, so only a nil one set by mistake fails.
func (s *Service) Check() error {
	if s.meaning == nil {
		return errors.New("search: the WorkspaceSearch port is nil")
	}
	if s.texts == nil {
		return errors.New("search: the Texts port is nil")
	}
	return nil
}
