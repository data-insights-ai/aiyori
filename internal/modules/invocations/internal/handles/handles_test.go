// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package handles_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
)

var now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// A handle lives 15 minutes from its issue and is stored only by its
// token's hash.
func TestAHandleLivesFifteenMinutesByItsHash(t *testing.T) {
	inv := uuid.NewV7()
	token, h, err := handles.Issue(rand.Reader, inv, now)
	if err != nil || h.InvocationID != inv || !h.ExpiresAt.Equal(now.Add(15*time.Minute)) || len(token) < 40 {
		t.Fatalf("%q %+v, %v", token, h, err)
	}
	if !bytes.Equal(h.TokenHash, handles.Hash(token)) || bytes.Contains(h.TokenHash, []byte(token)) {
		t.Errorf("hash %x of %q", h.TokenHash, token)
	}
	other, _, err := handles.Issue(rand.Reader, inv, now)
	if err != nil || other == token {
		t.Errorf("a second token %q, %v", other, err)
	}
	_, _, err = handles.Issue(bytes.NewReader(nil), inv, now)
	if err == nil {
		t.Error("issued without randomness")
	}
}

// A handle reads only with a live credential of its own agent, never
// together with Aiyori-Owner-Access, never once ended, past the reply's
// close or past its lifetime.
func TestAHandleReadsOnlyWhileEverythingHolds(t *testing.T) {
	agent := uuid.NewV7()
	h := handles.Handle{InvocationID: uuid.NewV7(), ExpiresAt: now.Add(handles.Lifetime)}
	call := handles.Call{Account: agent, Live: true, Now: now}
	ended := h
	ended.EndedAt, ended.EndReason = now, handles.PolicyOff
	for _, tc := range []struct {
		name   string
		h      handles.Handle
		agent  uuid.UUID
		closed bool
		call   handles.Call
		want   error
	}{
		{"its agent's live credential", h, agent, false, call, nil},
		{"a moment before it expires", h, agent, false, at(call, handles.Lifetime-time.Nanosecond), nil},
		{"with the owner's handle too", h, agent, false, owner(call), handles.ErrWithOwnerAccess},
		{"a credential that is not live", h, agent, false, dead(call), handles.ErrNoCredential},
		{"another account's credential", h, uuid.NewV7(), false, call, handles.ErrNoCredential},
		{"an invocation of nobody", h, uuid.UUID{}, false, handles.Call{Live: true, Now: now}, handles.ErrNoCredential},
		{"once ended", ended, agent, false, call, handles.ErrEnded},
		{"past the reply's close", h, agent, true, call, handles.ErrEnded},
		{"when it expires", h, agent, false, at(call, handles.Lifetime), handles.ErrExpired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := handles.Check(tc.h, tc.agent, tc.closed, tc.call)
			if !errors.Is(err, tc.want) || (tc.want == nil) != (err == nil) {
				t.Errorf("%v, want %v", err, tc.want)
			}
		})
	}
}

func at(c handles.Call, after time.Duration) handles.Call {
	c.Now = c.Now.Add(after)
	return c
}

func owner(c handles.Call) handles.Call {
	c.OwnerAccess = true
	return c
}

func dead(c handles.Call) handles.Call {
	c.Live = false
	return c
}

// Each event ends the handles of its scope and needs the ids of it; an
// unknown event ends none.
func TestAnEventsScope(t *testing.T) {
	inv, msg, agent, channel, asker := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	full := handles.Event{Invocation: inv, Message: msg, Agent: agent, Channel: channel, Asker: asker}
	for reason, want := range map[handles.Reason]handles.Scope{
		handles.ReplyClosed: {Invocation: inv}, handles.ReplyStopped: {Invocation: inv},
		handles.MentionDeleted: {Message: msg}, handles.MentionEdited: {Message: msg},
		handles.AskerDisabled: {Asker: asker}, handles.AskerErased: {Asker: asker}, handles.AskerLeft: {Asker: asker, Channel: channel},
		handles.PolicyOff: {Agent: agent, Channel: channel}, handles.ConsentWithdrawn: {Agent: agent, Channel: channel},
		handles.ConversationOff: {Channel: channel}, handles.AgentDisabled: {Agent: agent}, handles.AccessRevoked: {Agent: agent},
		handles.OwnerChanged: {Agent: agent}, handles.RuntimeNone: {Agent: agent}, handles.OwnerLeft: {Agent: agent, Channel: channel},
		handles.WorkspaceOff: {Every: true}, handles.IntegrationsOff: {Every: true},
	} {
		e := full
		e.Reason = reason
		got, err := e.Scope()
		if err != nil || got != want || got.Empty() {
			t.Errorf("%s: %+v, %v", reason, got, err)
		}
		if want.Every {
			continue
		}
		_, err = handles.Event{Reason: reason}.Scope()
		if !errors.Is(err, handles.ErrEvent) {
			t.Errorf("%s without its ids: %v", reason, err)
		}
	}
	_, err := handles.Event{Reason: "sunset", Agent: agent}.Scope()
	if !errors.Is(err, handles.ErrEvent) {
		t.Errorf("an unknown event: %v", err)
	}
	if !(handles.Scope{}).Empty() || (handles.Scope{Every: true}).Empty() {
		t.Error("Empty")
	}
}

// A scope missing one of two ids it needs is refused, not widened.
func TestAnEventMissingOneIDIsRefused(t *testing.T) {
	_, err := handles.Event{Reason: handles.PolicyOff, Agent: uuid.NewV7()}.Scope()
	if !errors.Is(err, handles.ErrEvent) {
		t.Errorf("policy off without the channel: %v", err)
	}
	_, err = handles.Event{Reason: handles.AskerLeft, Channel: uuid.NewV7()}.Scope()
	if !errors.Is(err, handles.ErrEvent) {
		t.Errorf("the asker left without the asker: %v", err)
	}
}
