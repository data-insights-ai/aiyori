// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package record is a channel's record: the decisions, open questions and
// action items assistants propose and people confirm, change and remove,
// an action item's owner told and reminded, and what a run remembers of
// it. It builds on the memory module's root (its store, ports and events);
// the wire hands it to the root's facade (memory.Service.Use).
package record

import "github.com/data-insights-ai/aiyori/internal/modules/memory"

// maxText bounds an entry's text, in characters.
const maxText = 500

// Service is the record on the module's root and the ports it was built on.
type Service struct {
	*memory.Service
	memory.Ports
}

// NewService returns the record on s.
func NewService(s *memory.Service) *Service { return &Service{Service: s, Ports: s.Ports()} }
