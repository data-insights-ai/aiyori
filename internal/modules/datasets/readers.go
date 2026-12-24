// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Who sees a data set (docs/explanation/data-sets.md, "Who sees it"): one
// rule (reads) for the browser, the API and an assistant, and what
// changing it does to rows somebody else's connection read.

const (
	maxPeople = 100
	maxGroups = 20
)

// normalize checks who reads a data set, the default for an empty
// audience being everyone who reads the channel.
func (t *Settings) normalize() error {
	if t.Audience == "" {
		t.Audience = AudienceChannel
	}
	if t.Audience != AudienceChosen {
		t.People, t.Groups = nil, nil
	}
	if t.Audience != AudienceOwn {
		t.Source = nil
	}
	t.People, t.Groups = sorted(t.People), sorted(t.Groups)
	switch t.Audience {
	case AudienceChannel:
	case AudienceChosen:
		if len(t.People)+len(t.Groups) == 0 || len(t.People) > maxPeople || len(t.Groups) > maxGroups {
			return fmt.Errorf("%w: readers: someone, at most %d people and %d groups", ErrInvalidInput, maxPeople, maxGroups)
		}
	case AudienceOwn:
		if t.Source == nil {
			return fmt.Errorf("%w: source: the setting own names a tool", ErrInvalidInput)
		}
		return t.Source.normalize()
	default:
		return fmt.Errorf("%w: audience: channel, chosen or own", ErrInvalidInput)
	}
	return nil
}

func sorted(ids []uuid.UUID) []uuid.UUID {
	return slices.Compact(slices.SortedFunc(slices.Values(ids), uuid.UUID.Compare))
}

// chosen reports whether person, who reads the channel, is among the
// readers of the rows and the name.
func (s *Service) chosen(ctx context.Context, person uuid.UUID, d DataSet) (bool, error) {
	if d.Audience != AudienceChosen || slices.Contains(d.People, person) {
		return true, nil
	}
	return s.chat.InGroups(ctx, person, d.Groups)
}

// stateOf is what p, who reads the channel, gets of the data set.
func (s *Service) stateOf(ctx context.Context, p identity.Principal, d DataSet) (State, error) {
	if d.Audience == AudienceOwn {
		state, _, err := s.sourceState(ctx, p, d)
		return state, err
	}
	ok, err := s.chosen(ctx, p.UserID, d)
	if err != nil || !ok {
		return StateRestricted, err
	}
	return StateReady, nil
}

// AllRead reports whether each of people may read the data set's rows: an
// assistant answering where others read along asks it. For AudienceOwn
// nobody shares any.
func (s *Service) AllRead(ctx context.Context, d DataSet, people []uuid.UUID) (bool, error) {
	if d.Audience == AudienceOwn {
		return false, nil
	}
	for _, person := range people {
		err := s.chat.Readable(ctx, person, d.ChannelID)
		if chat.Unreadable(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		ok, err := s.chosen(ctx, person, d)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// widens reports whether next lets someone read rows whom before did not.
// Before AudienceOwn there are no rows to show.
func widens(before, next Settings) bool {
	if before.Audience != AudienceChosen {
		return false
	}
	added := func(b, n []uuid.UUID) bool {
		return slices.ContainsFunc(n, func(id uuid.UUID) bool { return !slices.Contains(b, id) })
	}
	return next.Audience == AudienceChannel ||
		next.Audience == AudienceChosen && (added(before.People, next.People) || added(before.Groups, next.Groups))
}

// Change is what changes of a data set at Version; nil fields stay.
type Change struct {
	Version  int
	Name     *string
	Columns  []Column
	Key      *string
	Audience *Audience
	People   []uuid.UUID
	Groups   []uuid.UUID
	// Readers says People and Groups replace the readers.
	Readers bool
	Source  *Source
}

func (ch Change) of(d DataSet) DataSet {
	if ch.Name != nil {
		d.Name = *ch.Name
	}
	if ch.Columns != nil {
		d.Columns = ch.Columns
	}
	if ch.Key != nil {
		d.Key = *ch.Key
	}
	if ch.Audience != nil {
		d.Audience = *ch.Audience
	}
	if ch.Readers {
		d.People, d.Groups = ch.People, ch.Groups
	}
	if ch.Source != nil {
		d.Source = ch.Source
	}
	return d
}

// Update changes a data set, for its creator and the channel's owners.
// Narrowing who reads it takes effect at once. Widening keeps the rows
// written with the caller's rights alone and detaches the workflows of
// others: they were read with somebody's connection for fewer people.
func (s *Service) Update(ctx context.Context, id uuid.UUID, ch Change) (View, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return View{}, err
	}
	read, c, err := s.inChannel(ctx, id)
	if err != nil {
		return View{}, err
	}
	if !manages(p, c, read) {
		return View{}, ErrForbidden
	}
	if c.Archived() {
		return View{}, chat.ErrArchived
	}
	next := ch.of(read)
	if err := next.normalize(); err != nil {
		return View{}, err
	}
	if err := s.checkSource(ctx, p, &next, read.Source); err != nil {
		return View{}, err
	}
	var gone shown
	if read.Version != ch.Version {
		return View{}, ErrStale
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		gone, err = s.change(ctx, tx, p, next)
		return err
	})
	if err != nil {
		return View{}, err
	}
	s.record(ctx, p, audit.DataSetUpdated, chat.ChannelTarget(next.ChannelID), map[string]string{
		"dataSetId": id.String(), "audience": string(next.Audience), "rowsDeleted": strconv.Itoa(gone.rows),
	})
	return s.Get(ctx, id)
}

// change stores next in the place of the version it was made from, and
// takes away what its readers may not see.
func (s *Service) change(ctx context.Context, tx Store, p identity.Principal, next DataSet) (shown, error) {
	if err := tx.LockHolds(ctx); err != nil {
		return shown{}, err
	}
	before, err := tx.Lock(ctx, next.ID)
	if err != nil {
		return shown{}, err
	}
	if before.Version != next.Version {
		return shown{}, ErrStale
	}
	next.Version, next.UpdatedAt = before.Version+1, s.now()
	gone, err := s.show(ctx, tx, p, before, &next)
	if err != nil {
		return shown{}, err
	}
	if err := keepsShape(ctx, tx, before, next); err != nil {
		return shown{}, err
	}
	if err := tx.Update(ctx, next); err != nil {
		return shown{}, err
	}
	events := []Event{next.event()}
	if gone.asked {
		events = append(events, Event{ChannelID: next.ChannelID})
	}
	return gone, emitAll(ctx, tx, events)
}

// shown is what showing a data set to other readers took away: rows, and
// whether a first write waited for a person.
type shown struct {
	rows  int
	asked bool
}

// show removes what the readers next adds may not see and detaches the
// workflows whose owners did not agree to them.
func (s *Service) show(ctx context.Context, tx Store, p identity.Principal, before DataSet, next *DataSet) (shown, error) {
	var keeps uuid.UUID
	switch {
	case next.Audience == AudienceOwn && before.Audience != AudienceOwn:
	case widens(before.Settings, next.Settings):
		keeps = p.UserID
	default:
		return shown{}, nil
	}
	next.WidenedAt = next.UpdatedAt
	n, err := s.removeEach(ctx, tx, before, func(limit int) ([]Row, error) { return tx.RowsNotBy(ctx, before.ID, keeps, limit) })
	if err != nil {
		return shown{}, err
	}
	out := shown{rows: n}
	if out.asked, err = s.dropPending(ctx, tx, before); err != nil {
		return shown{}, err
	}
	if err := tx.Detach(ctx, before.ID, keeps); err != nil {
		return shown{}, err
	}
	left, err := tx.CountRows(ctx, []uuid.UUID{before.ID})
	if err != nil || left[before.ID] > 0 {
		return out, err
	}
	return out, tx.ClearWritten(ctx, before.ID)
}

// keepsShape refuses a change of the columns or the key the rows do not
// fit: while there are any, columns are only added.
func keepsShape(ctx context.Context, tx Store, before, next DataSet) error {
	fits := before.Key == next.Key && !slices.ContainsFunc(before.Columns, func(c Column) bool { return !slices.Contains(next.Columns, c) })
	if fits {
		return nil
	}
	n, err := tx.CountRows(ctx, []uuid.UUID{before.ID})
	if err != nil {
		return err
	}
	if n[before.ID] > 0 {
		return fmt.Errorf("%w: while the data set has rows, columns are only added and its key stays", ErrConflict)
	}
	return nil
}
