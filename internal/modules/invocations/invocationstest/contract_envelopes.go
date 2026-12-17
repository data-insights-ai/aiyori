// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"bytes"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// enveloping: an invocation reads back by id; a message's open external
// calls without membership read back, not a member's, a hosted one's or a
// closed one; a handle reads back by its invocation and takes a new token
// until it ends, keeping its expiry.
func enveloping(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	message := uuid.NewV7()
	external := invocation(uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), 1)
	external.MessageID = message
	member, hosted, closed := external, external, external
	member.ID, member.Member = uuid.NewV7(), true
	hosted.ID, hosted.Runtime = uuid.NewV7(), invocations.RuntimeHosted
	closed.ID, closed.Outcome, closed.ClosedAt = uuid.NewV7(), invocations.OutcomeAnswered, at(2)
	for _, i := range []invocations.Invocation{external, member, hosted, closed} {
		must(t, s.OpenInvocation(ctx, i))
	}
	got, err := s.Invocation(ctx, member.ID)
	if err != nil || got.ID != member.ID || !got.Member {
		t.Errorf("by id %+v, %v", got, err)
	}
	if _, err := s.Invocation(ctx, uuid.NewV7()); !errors.Is(err, invocations.ErrNotFound) {
		t.Errorf("an unknown id: %v", err)
	}
	open, err := s.OpenExternalOf(ctx, message)
	if err != nil || len(open) != 1 || open[0].ID != external.ID {
		t.Errorf("the message's open external calls %+v, %v", open, err)
	}
	retokening(t, s, external)
}

// retokening: the handle of the open external invocation, which has
// none yet, reads back by its invocation and takes a new token until it
// ends, keeping its expiry.
func retokening(t *testing.T, s invocations.Store, external invocations.Invocation) {
	ctx := t.Context()
	if _, ok, err := s.HandleOf(ctx, external.ID); err != nil || ok {
		t.Errorf("a handle before any: %v, %v", ok, err)
	}
	if ok, err := s.RetokenHandle(ctx, external.ID, bytes.Repeat([]byte{3}, 32)); err != nil || ok {
		t.Errorf("a new token for no handle: %v, %v", ok, err)
	}
	h := handleOf(external)
	must(t, s.IssueHandle(ctx, h))
	token := bytes.Repeat([]byte{4}, 32)
	if ok, err := s.RetokenHandle(ctx, external.ID, token); err != nil || !ok {
		t.Fatalf("a new token: %v, %v", ok, err)
	}
	read, ok, err := s.HandleOf(ctx, external.ID)
	if err != nil || !ok || !bytes.Equal(read.TokenHash, token) || !read.ExpiresAt.Equal(h.ExpiresAt) {
		t.Errorf("the handle %+v, %v, %v", read, ok, err)
	}
	_, err = s.EndHandles(ctx, invocations.HandleScope{Invocation: external.ID}, invocations.EndReplyClosed, at(3))
	must(t, err)
	if ok, err := s.RetokenHandle(ctx, external.ID, bytes.Repeat([]byte{5}, 32)); err != nil || ok {
		t.Errorf("a new token for an ended handle: %v, %v", ok, err)
	}
}
