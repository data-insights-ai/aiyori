// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// workflowRow is the workflow's row of kind with url, as the store's
// unique indexes find it; for a workflow the upgrade copied from a
// webhook, the webhook's own row stands in for its workflow row, first, and a
// copied outgoing webhook's for its endpoint of its URL.
func (s *Store) workflowRow(workflowID uuid.UUID, kind integrations.Kind, url string) (integrations.Integration, error) {
	if c, ok := s.d.integrations[workflowID]; ok && c.CopiedAt != nil {
		switch {
		case kind == integrations.KindWorkflow:
			return c, nil
		case kind == integrations.KindEndpoint && (c.Kind == integrations.KindOutgoing || c.Kind == integrations.KindCommand) && c.URL == url:
			return c, nil
		}
	}
	for _, i := range s.d.integrations {
		if i.WorkflowID == workflowID && i.Kind == kind && i.URL == url {
			return i, nil
		}
	}
	return integrations.Integration{}, integrations.ErrNotFound
}

// Uncopied implements integrations.Store.
func (s *Store) Uncopied(_ context.Context, after uuid.UUID, limit int) ([]integrations.Integration, error) {
	list := s.list(func(i integrations.Integration) bool {
		return copiedKind(i.Kind) && i.CopiedAt == nil && after.Compare(i.ID) < 0
	}, byID)
	return list[:min(limit, len(list))], nil
}

// CopiedSources implements integrations.Store.
func (s *Store) CopiedSources(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	list := s.list(func(i integrations.Integration) bool {
		source := copiedKind(i.Kind) || i.Kind == integrations.KindEndpoint && i.WorkflowID == i.ID
		return source && i.CopiedAt != nil && after.Compare(i.ID) < 0
	}, byID)
	ids := make([]uuid.UUID, 0, len(list))
	for _, i := range list[:min(limit, len(list))] {
		ids = append(ids, i.ID)
	}
	return ids, nil
}

// PauseCopied implements integrations.Store.
func (s *Store) PauseCopied(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	if i, ok := s.d.integrations[id]; ok && (i.Kind == integrations.KindIncoming || i.Kind == integrations.KindOutgoing) {
		i.PausedAt, i.CopiedAt = cmp.Or(i.PausedAt, &at), cmp.Or(i.CopiedAt, &at)
		s.d.integrations[id] = i
	}
	return nil
}

// WorkflowRow implements integrations.Store.
func (s *Store) WorkflowRow(_ context.Context, workflowID uuid.UUID) (integrations.Integration, error) {
	defer s.lock()()
	return s.workflowRow(workflowID, integrations.KindWorkflow, "")
}

// WorkflowEndpoint implements integrations.Store.
func (s *Store) WorkflowEndpoint(_ context.Context, workflowID uuid.UUID, url string) (integrations.Integration, error) {
	defer s.lock()()
	return s.workflowRow(workflowID, integrations.KindEndpoint, url)
}

// WorkflowEndpoints implements integrations.Store.
func (s *Store) WorkflowEndpoints(_ context.Context, workflowID uuid.UUID) ([]integrations.Integration, error) {
	return s.list(func(i integrations.Integration) bool {
		return i.WorkflowID == workflowID && i.Kind == integrations.KindEndpoint ||
			i.ID == workflowID && i.CopiedAt != nil && (i.Kind == integrations.KindOutgoing || i.Kind == integrations.KindCommand)
	}, func(a, b integrations.Integration) int { return strings.Compare(a.URL, b.URL) }), nil
}

// InsertWorkflowRow implements integrations.Store: the first row of a
// kind and URL stays.
func (s *Store) InsertWorkflowRow(_ context.Context, i integrations.Integration) error {
	defer s.lock()()
	if _, err := s.workflowRow(i.WorkflowID, i.Kind, i.URL); err == nil {
		return nil
	}
	s.d.integrations[i.ID] = i
	return nil
}

// RotateWorkflowSecret implements integrations.Store.
func (s *Store) RotateWorkflowSecret(_ context.Context, workflowID uuid.UUID, generation int, salt []byte) error {
	defer s.lock()()
	i, err := s.workflowRow(workflowID, integrations.KindWorkflow, "")
	if err != nil {
		return err
	}
	i.Generation, i.SecretSalt = generation, slices.Clone(salt)
	s.d.integrations[i.ID] = i
	return nil
}

// DeleteWorkflowRows implements integrations.Store.
func (s *Store) DeleteWorkflowRows(_ context.Context, workflowID uuid.UUID) error {
	defer s.lock()()
	gone := map[uuid.UUID]bool{}
	maps.DeleteFunc(s.d.integrations, func(id uuid.UUID, i integrations.Integration) bool {
		gone[id] = i.WorkflowID == workflowID || id == workflowID && copiedKind(i.Kind)
		return gone[id]
	})
	maps.DeleteFunc(s.d.deliveries, func(_ uuid.UUID, d integrations.Delivery) bool { return gone[d.IntegrationID] })
	maps.DeleteFunc(s.d.received, func(_ uuid.UUID, r integrations.Received) bool { return r.WorkflowID == workflowID })
	return nil
}

// InsertReceived implements integrations.Store.
func (s *Store) InsertReceived(_ context.Context, r integrations.Received) error {
	defer s.lock()()
	s.d.received[r.ID] = r
	return nil
}

// Received implements integrations.Store.
func (s *Store) Received(_ context.Context, id uuid.UUID) (integrations.Received, error) {
	defer s.lock()()
	r, ok := s.d.received[id]
	if !ok {
		return integrations.Received{}, integrations.ErrNotFound
	}
	return r, nil
}

// DeleteReceived implements integrations.Store.
func (s *Store) DeleteReceived(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.d.received, id)
	return nil
}

// DeleteReceivedBefore implements integrations.Store.
func (s *Store) DeleteReceivedBefore(_ context.Context, t time.Time) (int64, error) {
	defer s.lock()()
	n := len(s.d.received)
	maps.DeleteFunc(s.d.received, func(_ uuid.UUID, r integrations.Received) bool { return r.CreatedAt.Before(t) })
	return int64(n - len(s.d.received)), nil
}

// InsertCall implements integrations.Store: pending and due at its
// NextAttemptAt, once per id.
func (s *Store) InsertCall(_ context.Context, d integrations.Delivery) (bool, error) {
	defer s.lock()()
	if _, ok := s.d.integrations[d.IntegrationID]; !ok {
		return false, errNoIntegration
	}
	if _, ok := s.d.deliveries[d.ID]; ok {
		return false, nil
	}
	d.Attempt = egress.Attempt{Status: egress.DeliveryPending, NextAttemptAt: d.NextAttemptAt}
	d.CreatedAt, d.UpdatedAt = *d.NextAttemptAt, *d.NextAttemptAt
	s.d.deliveries[d.ID] = d
	return true, nil
}

// DeliveryByID implements integrations.Store.
func (s *Store) DeliveryByID(_ context.Context, id uuid.UUID) (integrations.Delivery, error) {
	defer s.lock()()
	d, ok := s.d.deliveries[id]
	if !ok {
		return integrations.Delivery{}, integrations.ErrNotFound
	}
	return d, nil
}

// copiedKind is a kind the upgrade copies into a workflow.
func copiedKind(k integrations.Kind) bool {
	return k == integrations.KindIncoming || k == integrations.KindOutgoing || k == integrations.KindCommand
}

// RetireCopiedCommand implements integrations.Store.
func (s *Store) RetireCopiedCommand(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	if i, ok := s.d.integrations[id]; ok && i.Kind == integrations.KindCommand {
		i.CopiedVisibility = i.Visibility
		i.Kind, i.WorkflowID, i.Generation, i.Visibility, i.CopiedAt = integrations.KindEndpoint, id, 0, "", cmp.Or(i.CopiedAt, &at)
		s.d.integrations[id] = i
	}
	return nil
}

// LockUncopied implements integrations.Store.
func (s *Store) LockUncopied(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	i, ok := s.d.integrations[id]
	switch {
	case !ok:
		return integrations.ErrNotFound
	case i.CopiedAt != nil:
		return integrations.ErrCopied
	}
	return nil
}

// MarkCopiedAsRead implements integrations.Store.
func (s *Store) MarkCopiedAsRead(_ context.Context, read integrations.Integration, at time.Time) (bool, error) {
	defer s.lock()()
	i, ok := s.d.integrations[read.ID]
	if !ok || i.CopiedAt != nil || !sameAsRead(i, read) {
		return false, nil
	}
	i.CopiedAt = &at
	s.d.integrations[read.ID] = i
	return true, nil
}

// sameAsRead reports whether i is as read was in what a copy reads.
func sameAsRead(i, read integrations.Integration) bool {
	pausedSame := (i.PausedAt == nil) == (read.PausedAt == nil) && (i.PausedAt == nil || i.PausedAt.Equal(*read.PausedAt))
	return i.URL == read.URL && slices.Equal(i.TriggerWords, read.TriggerWords) && i.Description == read.Description &&
		i.ArgumentHint == read.ArgumentHint && i.Visibility == read.Visibility && i.Overrides == read.Overrides &&
		i.Privileged == read.Privileged && pausedSame && i.CreatedBy == read.CreatedBy
}

// ResumeCopied implements integrations.Store.
func (s *Store) ResumeCopied(_ context.Context, id, by uuid.UUID, mayReachInternal bool, at time.Time) (integrations.EndedPause, error) {
	defer s.lock()()
	var ended integrations.EndedPause
	if i, ok := s.d.integrations[id]; ok && copiedKind(i.Kind) {
		i.CopiedAt = cmp.Or(i.CopiedAt, &at)
		if i.Kind != integrations.KindCommand {
			ended = integrations.EndedPause{At: i.PausedAt, Told: slices.Clone(i.PauseNotified)}
			i.PausedAt, i.CreatedBy, i.Privileged = nil, by, i.Privileged && mayReachInternal
		}
		s.d.integrations[id] = i
	}
	return ended, nil
}

// RestoreCopiedCommand implements integrations.Store.
func (s *Store) RestoreCopiedCommand(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	if i, ok := s.d.integrations[id]; ok && i.Kind == integrations.KindEndpoint && i.WorkflowID == id && i.CopiedAt != nil && i.CopiedVisibility != "" {
		i.Kind, i.WorkflowID, i.Visibility = integrations.KindCommand, uuid.UUID{}, i.CopiedVisibility
		s.d.integrations[id] = i
	}
	return nil
}
