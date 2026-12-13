// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// A run's key is the person's, reads only, reaches only the run's
// channel, ends with the run and is audited without its secret.
func TestARunKeyReadsOnlyTheRunsChannelUntilTheRunEnds(t *testing.T) {
	var log audittest.Recorder
	channel, run := uuid.NewV7(), uuid.NewV7()
	reads := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(reads), identity.WithAudit(&log))
	bob := h.Member()
	reads[channel] = []uuid.UUID{bob.User.ID}
	issued, err := h.accounts.IssueRunKey(t.Context(), serviceaccounts.RunKey{
		RunID: run, PersonID: bob.User.ID, ChannelID: channel, ExpiresAt: h.Now.Add(10 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(issued.Key.Scopes, []string{identity.ScopeIdentityRead}) || issued.Key.RunID == nil || *issued.Key.RunID != run {
		t.Errorf("the key %+v, want the read scopes only, for its run", issued.Key)
	}
	ctx, err := h.AsKey(issued.Token)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := identity.PrincipalFrom(ctx)
	if p.UserID != bob.User.ID || !p.Reaches(channel) || p.Reaches(uuid.NewV7()) || p.Allows(identity.ScopeIdentityWrite) {
		t.Errorf("principal %+v", p)
	}
	created := log.Entries()[len(log.Entries())-1]
	details := strings.Join(slices.Collect(maps.Values(created.Details)), " ")
	if created.Action != audit.APIKeyCreated || created.Details["run"] != run.String() || strings.Contains(details, issued.Token) {
		t.Errorf("the creation's entry %+v", created)
	}
	h.Advance(10 * time.Minute)
	if _, err := h.AsKey(issued.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("after the run's end: %v, want ErrUnauthenticated", err)
	}
}

func TestARunKeyNeedsAnEnabledPersonWhoReadsTheChannel(t *testing.T) {
	channel := uuid.NewV7()
	reads := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(reads))
	bob := h.Member()
	in := serviceaccounts.RunKey{RunID: uuid.NewV7(), PersonID: bob.User.ID, ChannelID: channel, ExpiresAt: h.Now.Add(time.Minute)}
	if _, err := h.accounts.IssueRunKey(t.Context(), in); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("a channel bob does not read: %v, want identity.ErrInvalidInput", err)
	}
	reads[channel] = []uuid.UUID{bob.User.ID}
	if _, err := h.Accounts.DisableUser(h.As(h.Admin().Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.accounts.IssueRunKey(t.Context(), in); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a disabled person: %v, want identity.ErrNotFound", err)
	}
}

// A run asked for with an API key reads no more than that key: the run's
// key has only the read scopes both have, and none once the asker's key
// is revoked or does not reach the run's channel (ADR 0009).
func TestARunKeyReadsNoMoreThanTheKeyThatAsked(t *testing.T) {
	channel := uuid.NewV7()
	reads := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(reads))
	bob := h.Member()
	reads[channel] = []uuid.UUID{bob.User.ID}
	asker := func(channels ...uuid.UUID) uuid.UUID {
		key := identity.APIKey{
			ID: uuid.NewV7(), UserID: bob.User.ID, Name: "agent", Scopes: []string{identity.ScopeIdentityRead, identity.ScopeIdentityWrite}, Channels: channels,
			CreatedAt: h.Now, ExpiresAt: h.Now.Add(time.Hour),
		}
		if err := h.Store.InsertAPIKey(t.Context(), key); err != nil {
			t.Fatal(err)
		}
		return key.ID
	}
	in := serviceaccounts.RunKey{RunID: uuid.NewV7(), PersonID: bob.User.ID, AskerKeyID: asker(), ChannelID: channel, ExpiresAt: h.Now.Add(time.Minute)}
	issued, err := h.accounts.IssueRunKey(t.Context(), in)
	if err != nil || !slices.Equal(issued.Key.Scopes, []string{identity.ScopeIdentityRead}) {
		t.Fatalf("the key %+v, %v; want the asker's read scopes only", issued.Key, err)
	}
	elsewhere := in
	elsewhere.RunID, elsewhere.AskerKeyID = uuid.NewV7(), asker(uuid.NewV7())
	if _, err := h.accounts.IssueRunKey(t.Context(), elsewhere); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("an asker's key that does not reach the channel: %v", err)
	}
	if err := h.Store.RevokeAPIKey(t.Context(), in.AskerKeyID, bob.User.ID, h.Now); err != nil {
		t.Fatal(err)
	}
	in.RunID = uuid.NewV7()
	if _, err := h.accounts.IssueRunKey(t.Context(), in); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a revoked asker's key: %v", err)
	}
}

// The key goes when its run ends; a run that crashed leaves a key the
// sweep deletes once its time ended.
func TestARunKeyIsDeletedAtTheRunsEndOrByTheSweep(t *testing.T) {
	var log audittest.Recorder
	channel := uuid.NewV7()
	reads := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(reads), identity.WithAudit(&log))
	bob := h.Member()
	reads[channel] = []uuid.UUID{bob.User.ID}
	issue := func(d time.Duration) identity.IssuedAPIKey {
		issued, err := h.accounts.IssueRunKey(t.Context(), serviceaccounts.RunKey{
			RunID: uuid.NewV7(), PersonID: bob.User.ID, ChannelID: channel, ExpiresAt: h.Now.Add(d),
		})
		if err != nil {
			t.Fatal(err)
		}
		return issued
	}
	ended, crashed, later := issue(time.Minute), issue(time.Minute), issue(time.Hour)
	if err := h.accounts.DeleteRunKey(t.Context(), *ended.Key.RunID); err != nil {
		t.Fatal(err)
	}
	if err := h.accounts.DeleteRunKey(t.Context(), *ended.Key.RunID); err != nil {
		t.Errorf("deleting twice: %v", err)
	}
	if _, err := h.Store.APIKeyByID(t.Context(), ended.Key.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the ended run's key: %v, want it deleted", err)
	}
	h.Advance(time.Minute)
	if n, err := h.accounts.DeleteExpiredRunKeys(t.Context()); err != nil || n != 1 {
		t.Fatalf("the sweep deleted %d (%v), want the crashed run's key", n, err)
	}
	if _, err := h.Store.APIKeyByID(t.Context(), crashed.Key.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the crashed run's key: %v, want it deleted", err)
	}
	if _, err := h.Store.APIKeyByID(t.Context(), later.Key.ID); err != nil {
		t.Errorf("a running run's key: %v, want it kept", err)
	}
	revoked := log.Entries()[len(log.Entries())-1]
	if revoked.Action != audit.APIKeyRevoked || revoked.Details["run"] != crashed.Key.RunID.String() {
		t.Errorf("the sweep's entry %+v", revoked)
	}
}
