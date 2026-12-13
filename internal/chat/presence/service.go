// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package presence is chat's presence, typing and statuses: who is
// online, away or offline, what people say about themselves beside their
// name, and who types where. A browser names the people it shows (Watch)
// and hears only their states, which each replica sends once a second
// for the people whose state changed there (FlushStates). It builds on
// chat's kernel (chat.Kernel).
package presence

import (
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Service is what presence does. Every method acts for the caller in the
// context (identity.PrincipalFrom).
type Service struct {
	k     chat.Kernel
	store Store
	// live and publisher keep presence and send typing (WithLive).
	live       Live
	publisher  Publisher
	appearance Appearance
	// broadcaster and watchers carry states to the connections that
	// watch them (WithStates); dnd reads do not disturb (WithDoNotDisturb).
	broadcaster Broadcaster
	watchers    Watchers
	dnd         DoNotDisturb
	changed     changed
	times       presenceTimes
}

// Option configures the service.
type Option func(*Service)

// WithStates gives the service where state batches go and where the
// connections' watch lists are kept; without it nothing is told and
// Watch fails.
func WithStates(b Broadcaster, w Watchers) Option {
	return func(s *Service) { s.broadcaster, s.watchers = b, w }
}

// WithDoNotDisturb lets states carry do not disturb; without it nobody
// has it on.
func WithDoNotDisturb(d DoNotDisturb) Option { return func(s *Service) { s.dnd = d } }

// New builds presence on chat's core and store.
func New(core *chat.Service, store Store, opts ...Option) *Service {
	s := &Service{k: core.Kernel(), store: store, times: defaultPresenceTimes}
	for _, opt := range opts {
		opt(s)
	}
	return s
}
