// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package egresstest has a fake of the egress client's Send for the
// modules that send signed requests out (webhooks, commands, shares),
// and a real client to a test server (To).
package egresstest

import (
	"context"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// Sender answers every request with Answer (204 when nil) and records it.
type Sender struct {
	mu       sync.Mutex
	Answer   func(egress.Request) (egress.Response, error)
	requests []egress.Request
}

// Send answers as egress.Client.Send does.
func (s *Sender) Send(_ context.Context, r egress.Request) (egress.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, r)
	answer := s.Answer
	s.mu.Unlock()
	if answer == nil {
		return egress.Response{Status: 204}, nil
	}
	return answer(r)
}

// Requests returns what was sent so far.
func (s *Sender) Requests() []egress.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]egress.Request(nil), s.requests...)
}
