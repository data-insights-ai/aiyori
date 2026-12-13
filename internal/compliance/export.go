// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance

import (
	"context"
	"fmt"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	idrecords "github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// Export is everything the workspace keeps about one person (GDPR Art.
// 15, 20): the core's parts, then every module's. What can be long is a
// sequence, read while it is written out, so its size does not bound the
// api's memory.
type Export struct {
	At        time.Time
	Account   idrecords.AccountData
	Notify    preferences.Preferences
	Reactions []chat.Reaction
	// Chat is the person's channels, status, saves, pins and files.
	Chat          records.PersonalData
	Messages      iter.Seq2[records.AuthoredMessage, error]
	Notifications iter.Seq2[notify.Notification, error]
	// Parts write each module's fields, in the order of the module list.
	Parts []func(module.ExportWriter)
	// Audit holds the entries that name the person, as actor or target.
	Audit iter.Seq2[audit.Event, error]
}

// Export returns the caller's own data. A key may export it with the
// scope compliance:read; one limited to channels may not, as the export
// spans every channel (the contract's x-channels).
func (s *Service) Export(ctx context.Context) (Export, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Export{}, err
	}
	me := p.UserID
	e := Export{At: s.now(), Messages: s.deps.Chats.MessagesBy(ctx, me), Notifications: s.deps.Notifications.NotificationsOf(ctx, me)}
	if e.Account, err = s.deps.Accounts.AccountData(ctx, me); err != nil {
		return Export{}, err
	}
	if e.Notify, err = s.deps.Notifications.PreferencesOf(ctx, me); err != nil {
		return Export{}, err
	}
	if e.Reactions, err = s.deps.Chats.ReactionsBy(ctx, me); err != nil {
		return Export{}, err
	}
	if e.Chat, err = s.deps.Chats.PersonalDataOf(ctx, me); err != nil {
		return Export{}, err
	}
	for _, part := range s.deps.Parts {
		if part.Export == nil {
			continue
		}
		write, err := part.Export(ctx, me)
		if err != nil {
			return Export{}, fmt.Errorf("export from %s: %w", part.Module, err)
		}
		e.Parts = append(e.Parts, write)
	}
	if e.Audit, err = s.deps.Audit.About(ctx, me); err != nil {
		return Export{}, err
	}
	s.record(ctx, audit.PersonalDataExported, userTarget(me), nil)
	return e, nil
}

// NamesAsActor tells an export whether an entry names the person as who
// acted, or as who asked an assistant's run the work role recorded
// (audit.RequestedBy, which the api sets there from the run); otherwise it
// names them as what it was done to, as in the api's own entries that name
// who asked beside who acted (an answer someone stopped).
func NamesAsActor(e audit.Event, person uuid.UUID) bool {
	return e.Actor == person || (e.Details[audit.HandedBy] != "" && e.Details[audit.RequestedBy] == person.String())
}
