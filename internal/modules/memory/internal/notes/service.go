// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package notes is what a person gives their own assistants to keep: a
// preference or context each reads in their own runs, which only that
// person sees and changes. It builds on the memory module's root; the
// runs read the notes through the root's facade (memory.Service.NotesFor).
package notes

import "github.com/data-insights-ai/aiyori/internal/modules/memory"

// maxNote bounds a note's text, in characters.
const maxNote = 1000

// Service is the notes on the module's root and the ports it was built on.
type Service struct {
	*memory.Service
	memory.Ports
}

// NewService returns the notes on s.
func NewService(s *memory.Service) *Service { return &Service{Service: s, Ports: s.Ports()} }
