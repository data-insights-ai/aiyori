// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

// Summaries implements assistant.Summaries on the schema assistant.
type Summaries struct {
	pool *pgxbackend.Pool
	held HeldAmong
}

// HeldAmong says which of the messages legal holds keep (chat's
// records.Service.HeldAmong).
type HeldAmong func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)

// NewSummaries returns the summaries on pool. Without held, which only
// the api's removals need, a removal fails rather than take what a legal
// hold keeps.
func NewSummaries(pool *pgxbackend.Pool, held HeldAmong) *Summaries {
	return &Summaries{pool: pool, held: held}
}

// Summary implements assistant.Summaries.
func (s *Summaries) Summary(ctx context.Context, key summaries.SummaryKey) (summaries.Summary, bool, error) {
	row, err := s.q(ctx).Summary(ctx, gen.SummaryParams{AssistantID: key.AssistantID, ChannelID: key.ChannelID, ThreadRootID: key.ThreadRootID})
	if errors.Is(err, pgx.ErrNoRows) {
		return summaries.Summary{}, false, nil
	}
	if err != nil {
		return summaries.Summary{}, false, err
	}
	return summaryOf(row), true, nil
}

// SaveSummary implements assistant.Summaries: the first summary of a
// conversation is inserted, a later one replaces the one it extends.
func (s *Summaries) SaveSummary(ctx context.Context, sum summaries.Summary, after uuid.UUID) (bool, error) {
	var n int64
	var err error
	if after == (uuid.UUID{}) {
		n, err = s.q(ctx).InsertSummary(ctx, gen.InsertSummaryParams{
			AssistantID: sum.AssistantID, ChannelID: sum.ChannelID, ThreadRootID: sum.ThreadRootID, PersonID: nullable(sum.PersonID),
			Text: sum.Text, ThroughID: sum.Through, Messages: sum.Messages, OldestAt: sum.OldestAt, UpdatedAt: sum.UpdatedAt,
		})
	} else {
		n, err = s.q(ctx).ExtendSummary(ctx, gen.ExtendSummaryParams{
			AssistantID: sum.AssistantID, ChannelID: sum.ChannelID, ThreadRootID: sum.ThreadRootID, PersonID: nullable(sum.PersonID),
			Text: sum.Text, ThroughID: sum.Through, Messages: sum.Messages, OldestAt: sum.OldestAt, UpdatedAt: sum.UpdatedAt, After: after,
		})
	}
	return n == 1, err
}

// PersonSummaries implements assistant.Summaries.
func (s *Summaries) PersonSummaries(ctx context.Context, personID, channelID uuid.UUID) ([]summaries.Summary, error) {
	rows, err := s.q(ctx).PersonSummaries(ctx, gen.PersonSummariesParams{PersonID: &personID, ChannelID: channelID})
	if err != nil {
		return nil, err
	}
	out := make([]summaries.Summary, len(rows))
	for i, r := range rows {
		out[i] = summaryOf(r)
	}
	return out, nil
}

// DeletePersonSummaries implements assistant.Summaries: those that fold a
// message a legal hold keeps stay.
func (s *Summaries) DeletePersonSummaries(ctx context.Context, personID, channelID uuid.UUID) (int, error) {
	return s.keepingHeld(ctx, func(q *gen.Queries) ([]uuid.UUID, error) {
		return q.PersonSummaryMessages(ctx, gen.PersonSummaryMessagesParams{PersonID: personID, ChannelID: channelID})
	}, func(q *gen.Queries, c checked) (int64, error) {
		return q.DeletePersonSummaries(ctx, gen.DeletePersonSummariesParams{PersonID: personID, ChannelID: channelID, Keep: c.keep, Checked: c.ids})
	})
}

// DropSummary implements assistant.Summaries.
func (s *Summaries) DropSummary(ctx context.Context, key summaries.SummaryKey) error {
	return s.q(ctx).DropSummary(ctx, gen.DropSummaryParams{AssistantID: key.AssistantID, ChannelID: key.ChannelID, ThreadRootID: key.ThreadRootID})
}

// ForgetMessage implements assistant.Summaries: the summaries that fold
// the message go, but one that folds a message a legal hold keeps.
func (s *Summaries) ForgetMessage(ctx context.Context, messageID uuid.UUID) (int, error) {
	return s.keepingHeld(ctx, func(q *gen.Queries) ([]uuid.UUID, error) {
		return q.ForgottenSummaryMessages(ctx, messageID)
	}, func(q *gen.Queries, c checked) (int64, error) {
		return q.ForgetSummaryMessage(ctx, gen.ForgetSummaryMessageParams{MessageID: messageID, Keep: c.keep, Checked: c.ids})
	})
}

// ExpireSummaries implements assistant.Summaries.
func (s *Summaries) ExpireSummaries(ctx context.Context, e records.Expiry) (int, error) {
	return s.keepingHeld(ctx, func(q *gen.Queries) ([]uuid.UUID, error) {
		return q.ExpiringSummaryMessages(ctx, gen.ExpiringSummaryMessagesParams{Before: e.Before, ChannelID: e.Channel})
	}, func(q *gen.Queries, c checked) (int64, error) {
		return q.ExpireSummaries(ctx, gen.ExpireSummariesParams{Before: e.Before, ChannelID: e.Channel, Keep: c.keep, Checked: c.ids})
	})
}

// keepingHeld removes summaries in one transaction under chat.HoldsLock,
// held shared: it reads the messages they fold, asks chat which a legal
// hold keeps and removes the summaries that fold none of those. A
// summary that folds a message chat was not asked about, written or
// extended in between, stays for the next removal.
func (s *Summaries) keepingHeld(
	ctx context.Context, folded func(*gen.Queries) ([]uuid.UUID, error), remove func(*gen.Queries, checked) (int64, error),
) (int, error) {
	if s.held == nil {
		return 0, errNoHolds
	}
	var removed int64
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.LockHolds(ctx); err != nil {
			return err
		}
		ids, err := folded(q)
		if err != nil {
			return err
		}
		keep := []uuid.UUID{}
		if len(ids) > 0 {
			// chat's records join this transaction through ctx: no second
			// connection while it holds the holds lock.
			if keep, err = s.held(ctx, ids); err != nil {
				return err
			}
		}
		if keep == nil {
			keep = []uuid.UUID{} // && of NULL holds for no row
		}
		if ids == nil {
			ids = []uuid.UUID{}
		}
		removed, err = remove(q, checked{ids: ids, keep: keep})
		return err
	})
	return int(removed), err
}

// checked are the messages chat was asked about and those of them a
// legal hold keeps: a removal takes only summaries that fold the first
// and none of the second.
type checked struct{ ids, keep []uuid.UUID }

// errNoHolds is a removal without chat's answer on holds.
var errNoHolds = errors.New("assistant/postgres: no answer on legal holds")

func summaryOf(r gen.AssistantSummary) summaries.Summary {
	out := summaries.Summary{
		AssistantID: r.AssistantID, ChannelID: r.ChannelID, ThreadRootID: r.ThreadRootID,
		Text: r.Text, Through: r.ThroughID, Messages: r.Messages, OldestAt: r.OldestAt, UpdatedAt: r.UpdatedAt,
	}
	if r.PersonID != nil {
		out.PersonID = *r.PersonID
	}
	return out
}
