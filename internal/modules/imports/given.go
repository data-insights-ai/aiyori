// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports

import (
	"context"
	"uuid"
)

// A reaction or an acknowledgement an import gave a message is recorded
// (Given, imports.given), and a run again gives only what no run gave
// before: one a person withdrew here since stays withdrawn, as a deleted
// message stays deleted, while one new at the source (a newer export)
// comes along. The records go with the person (EraseMember) and with the
// message: at once when it is deleted here (ForgetMessage, on
// message.deleted), within a day when retention or an erasure removes it
// (ForgetGone), so "this person reacted so" never outlives either.

// gone is how many messages ForgetGone asks chat about at once.
const gone = 500

// ForgetMessage forgets what imports gave a message deleted here
// (message.deleted).
func (s *Service) ForgetMessage(ctx context.Context, id uuid.UUID) error {
	return s.p.Store.ForgetGiven(ctx, []uuid.UUID{id})
}

// ForgetGone forgets what imports gave messages that are no more or
// deleted, retention's and an erasure's among them, a page at a time,
// and returns how many messages it forgot. It reads every record: two
// queries and one question to chat per 500 messages imports gave to,
// whatever expired. So it runs once a day (jobs.ForgetGoneEvery), not
// with each hourly retention sweep: chat tells no module which messages
// retention or an erasure removed, and retention goes by a thread's
// first message, so a reply's own id says nothing of when it goes.
func (s *Service) ForgetGone(ctx context.Context) (int, error) {
	n := 0
	for after := (uuid.UUID{}); ; {
		ids, err := s.p.Store.GivenMessages(ctx, after, gone)
		if err != nil || len(ids) == 0 {
			return n, err
		}
		goneIDs, err := s.p.Chats.Gone(ctx, ids)
		if err != nil {
			return n, err
		}
		if err := s.p.Store.ForgetGiven(ctx, goneIDs); err != nil {
			return n, err
		}
		n += len(goneIDs)
		if len(ids) < gone {
			return n, nil
		}
		after = ids[len(ids)-1]
	}
}
