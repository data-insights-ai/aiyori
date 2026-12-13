// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

// Summaries is an in-memory assistant.Summaries.
type Summaries struct {
	mu   sync.Mutex
	byID map[summaries.SummaryKey]summaries.Summary
}

// NewSummaries returns an empty Summaries.
func NewSummaries() *Summaries {
	return &Summaries{byID: map[summaries.SummaryKey]summaries.Summary{}}
}

// Summary implements assistant.Summaries.
func (s *Summaries) Summary(_ context.Context, key summaries.SummaryKey) (summaries.Summary, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out, ok := s.byID[key]
	return cloneSummary(out), ok, nil
}

// SaveSummary implements assistant.Summaries.
func (s *Summaries) SaveSummary(_ context.Context, sum summaries.Summary, after uuid.UUID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID[sum.SummaryKey].Through != after {
		return false, nil
	}
	s.byID[sum.SummaryKey] = cloneSummary(sum)
	return true, nil
}

// PersonSummaries implements assistant.Summaries.
func (s *Summaries) PersonSummaries(_ context.Context, personID, channelID uuid.UUID) ([]summaries.Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []summaries.Summary
	for _, sum := range s.byID {
		if ofPerson(sum, personID, channelID) {
			out = append(out, cloneSummary(sum))
		}
	}
	// By conversation, as the table lists them.
	slices.SortFunc(out, func(x, y summaries.Summary) int {
		return cmp.Or(x.ChannelID.Compare(y.ChannelID), x.AssistantID.Compare(y.AssistantID))
	})
	return out, nil
}

// DeletePersonSummaries implements assistant.Summaries.
func (s *Summaries) DeletePersonSummaries(_ context.Context, personID, channelID uuid.UUID) (int, error) {
	return s.deleteWhere(func(sum summaries.Summary) bool { return ofPerson(sum, personID, channelID) }), nil
}

// DropSummary implements assistant.Summaries.
func (s *Summaries) DropSummary(_ context.Context, key summaries.SummaryKey) error {
	s.deleteWhere(func(sum summaries.Summary) bool { return sum.SummaryKey == key })
	return nil
}

// ForgetMessage implements assistant.Summaries.
func (s *Summaries) ForgetMessage(_ context.Context, messageID uuid.UUID) (int, error) {
	return s.deleteWhere(func(sum summaries.Summary) bool { return slices.Contains(sum.Messages, messageID) }), nil
}

// ExpireSummaries implements assistant.Summaries.
func (s *Summaries) ExpireSummaries(_ context.Context, e records.Expiry) (int, error) {
	return s.deleteWhere(func(sum summaries.Summary) bool {
		in := sum.ChannelID == e.Channel || e.Channel == (uuid.UUID{})
		return in && sum.OldestAt.Before(e.Before)
	}), nil
}

func (s *Summaries) deleteWhere(match func(summaries.Summary) bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for key, sum := range s.byID {
		if match(sum) {
			delete(s.byID, key)
			n++
		}
	}
	return n
}

func ofPerson(s summaries.Summary, personID, channelID uuid.UUID) bool {
	return s.PersonID == personID && personID != (uuid.UUID{}) && (channelID == (uuid.UUID{}) || s.ChannelID == channelID)
}

func cloneSummary(s summaries.Summary) summaries.Summary {
	s.Messages = slices.Clone(s.Messages)
	return s
}
