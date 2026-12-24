// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Service is what the module does. Every method but those for a person's
// data and the legal holds acts for the caller in the context
// (identity.PrincipalFrom).
type Service struct {
	store     Store
	chat      Chat
	accounts  Accounts
	audit     Audit
	holds     Holds
	sources   module.AssistantTools
	calls     Limiter
	ceilings  Limits
	demo      bool
	now       func() time.Time
	workflows Workflows
}

// Option changes how a Service is built.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithCeilings sets the operator's ceilings.
func WithCeilings(l Limits) Option { return func(s *Service) { s.ceilings = l } }

// WithHolds asks h what legal holds keep; without it nothing that a hold
// may cover is removed.
func WithHolds(h Holds) Option { return func(s *Service) { s.holds = h } }

// WithSources lets data sets of AudienceOwn call the reading tools of a
// reader's connections, each reader's calls bounded by l (nil: nothing
// bounds them).
func WithSources(tools module.AssistantTools, l Limiter) Option {
	return func(s *Service) { s.sources, s.calls = tools, l }
}

// WithDemo says the instance erases visitors for good (identity.ErasedSweep).
func WithDemo(demo bool) Option { return func(s *Service) { s.demo = demo } }

// NewService builds the service on its store, chat, the accounts and the
// audit log.
func NewService(store Store, chats Chat, accounts Accounts, log Audit, opts ...Option) *Service {
	s := &Service{store: store, chat: chats, accounts: accounts, audit: log, ceilings: DefaultCeilings, now: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// New is a data set to create.
type New struct {
	Name    string
	Columns []Column
	Key     string
	Settings
	Asked Asked
}

// Asked is the assistant's run that creates a data set and the person it
// does so for; zero for a person who creates one themselves.
type Asked struct {
	RunID, PersonID uuid.UUID
}

// Create keeps an empty data set in a channel, for whoever may post there.
// A run that creates again what its assistant made there and nothing
// filled yet gets that one: its call may be repeated, also after a commit
// whose answer was lost.
func (s *Service) Create(ctx context.Context, channelID uuid.UUID, in New) (View, error) {
	p, d, c, err := s.checked(ctx, channelID, in)
	if err != nil {
		return View{}, err
	}
	now := s.now()
	d.ID, d.Version, d.CreatedBy, d.CreatedAt, d.UpdatedAt = uuid.NewV7(), 1, p.UserID, now, now
	pol, err := s.effective(ctx)
	if err != nil {
		return View{}, err
	}
	kept, err := s.insert(ctx, d, pol.Limits.PerChannel, in.Asked)
	if err != nil {
		return View{}, err
	}
	if kept.ID == d.ID {
		details := map[string]string{"dataSetId": d.ID.String(), "audience": string(d.Audience)}
		if in.Asked != (Asked{}) {
			details[audit.Run], details[audit.RequestedBy] = in.Asked.RunID.String(), in.Asked.PersonID.String()
		}
		s.record(ctx, p, audit.DataSetCreated, chat.ChannelTarget(channelID), details)
	}
	return s.view(ctx, p, c, kept)
}

// insert stores d, or answers the one a run's assistant made like it.
func (s *Service) insert(ctx context.Context, d DataSet, limit int, asked Asked) (DataSet, error) {
	kept := d
	err := s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if asked != (Asked{}) {
			twin, err := tx.EmptyTwin(ctx, d)
			if !errors.Is(err, ErrNotFound) {
				kept = twin
				return err
			}
		}
		if err := tx.Insert(ctx, d, limit); err != nil {
			return err
		}
		return tx.Emit(ctx, d.event())
	})
	return kept, err
}

// MayCreate checks, without storing anything, that the caller may create a
// data set in a channel.
func (s *Service) MayCreate(ctx context.Context, channelID uuid.UUID) error {
	_, err := s.writable(ctx, channelID)
	return err
}

// Check refuses what Create would, writing nothing. For a channel that is
// not there yet (the zero id) it checks what holds in any: the name, the
// columns and the settings.
func (s *Service) Check(ctx context.Context, channelID uuid.UUID, in New) error {
	_, _, _, err := s.checked(ctx, channelID, in)
	return err
}

// checked is in as the data set the caller may create, without its id.
func (s *Service) checked(ctx context.Context, channelID uuid.UUID, in New) (identity.Principal, DataSet, chat.ChannelView, error) {
	d := DataSet{ChannelID: channelID, Name: in.Name, Columns: in.Columns, Key: in.Key, Settings: in.Settings}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, d, chat.ChannelView{}, err
	}
	err = d.normalize()
	if err != nil || channelID == (uuid.UUID{}) {
		return p, d, chat.ChannelView{}, err
	}
	c, err := s.writable(ctx, channelID)
	if err != nil {
		return p, d, c, err
	}
	return p, d, c, s.checkSource(ctx, p, &d, nil)
}

// normalize checks a data set's name, columns and settings.
func (d *DataSet) normalize() error {
	var err error
	if d.Name, err = nameOf(d.Name); err != nil {
		return err
	}
	if err := checkColumns(d.Columns, d.Key); err != nil {
		return err
	}
	return d.Settings.normalize()
}

func (d DataSet) event() Event { return Event{ChannelID: d.ChannelID, DataSetID: d.ID} }

// writable is the channel, once the caller may write data sets in it:
// whoever may post there, and nowhere the server cannot read.
func (s *Service) writable(ctx context.Context, channelID uuid.UUID) (chat.ChannelView, error) {
	c, err := s.chat.DocumentsChannel(ctx, channelID)
	if err != nil {
		return chat.ChannelView{}, err
	}
	if c.Encrypted {
		return chat.ChannelView{}, fmt.Errorf("%w: an end-to-end encrypted channel has no data sets", ErrConflict)
	}
	return c, s.chat.CanPost(ctx, channelID, chat.NewMessage{})
}

// inChannel is the data set, once the caller reads its channel; whether
// they read its rows is reads'.
func (s *Service) inChannel(ctx context.Context, id uuid.UUID) (DataSet, chat.ChannelView, error) {
	d, err := s.store.DataSet(ctx, id)
	if err != nil {
		return DataSet{}, chat.ChannelView{}, err
	}
	c, err := s.chat.DocumentsChannel(ctx, d.ChannelID)
	if chat.Unreadable(err) {
		return DataSet{}, chat.ChannelView{}, ErrNotFound
	}
	return d, c, err
}

// manages reports whether p changes the data set's settings: its creator
// and the channel's owners. A direct conversation has no owner: each of
// its people manages it.
func manages(p identity.Principal, c chat.ChannelView, d DataSet) bool {
	return d.CreatedBy == p.UserID || c.Role == chat.RoleOwner || c.Kind == chat.KindDirect && c.Role != ""
}

// Get is a data set as the caller may see it.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (View, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return View{}, err
	}
	d, c, err := s.inChannel(ctx, id)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, p, c, d)
}

func (s *Service) view(ctx context.Context, p identity.Principal, c chat.ChannelView, d DataSet) (View, error) {
	vs, err := s.views(ctx, p, c, []DataSet{d})
	if err != nil {
		return View{}, err
	}
	return vs[0], nil
}

// views are data sets of one channel as p sees them.
func (s *Service) views(ctx context.Context, p identity.Principal, c chat.ChannelView, ds []DataSet) ([]View, error) {
	ids := make([]uuid.UUID, len(ds))
	for i, d := range ds {
		ids[i] = d.ID
	}
	counts, err := s.store.CountRows(ctx, ids)
	if err != nil {
		return nil, err
	}
	fillers, err := s.store.Fillers(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]View, len(ds))
	for i, d := range ds {
		out[i] = View{DataSet: d, Manages: manages(p, c, d), Rows: counts[d.ID]}
		if out[i].State, err = s.stateOf(ctx, p, d); err != nil {
			return nil, err
		}
		// Who does not read the data set is told of no workflow (toDataSet).
		if out[i].State == StateRestricted {
			continue
		}
		if out[i].Fillers, err = s.fillings(ctx, fillers[d.ID]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// List pages through a channel's data sets, the newest first: those whose
// name the caller may read, and those they manage. One left out does not
// end a page early.
func (s *Service) List(ctx context.Context, channelID, before uuid.UUID, limit int) (chat.Page[View], error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.Page[View]{}, err
	}
	c, err := s.chat.DocumentsChannel(ctx, channelID)
	if err != nil {
		return chat.Page[View]{}, err
	}
	limit = paging.Limit(limit)
	items, err := s.store.Of(ctx, channelID, before, limit+1)
	if err != nil {
		return chat.Page[View]{}, err
	}
	var next uuid.UUID
	if len(items) > limit {
		items, next = items[:limit], items[limit-1].ID
	}
	views, err := s.views(ctx, p, c, items)
	if err != nil {
		return chat.Page[View]{}, err
	}
	views = slices.DeleteFunc(views, func(v View) bool { return v.State == StateRestricted && !v.Manages })
	return chat.Page[View]{Items: views, Next: next}, nil
}

// Delete removes a data set with its rows, for its creator, the channel's
// owners and admins. What a legal hold covers is copied for it.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.delete(ctx, id, func(context.Context, Store) (bool, error) { return false, nil })
	return err
}

// DeleteUnused is Delete of a data set without rows that no workflow
// fills, and reports whether it was one. It looks under the data set's
// lock, so that a first row written meanwhile keeps it.
func (s *Service) DeleteUnused(ctx context.Context, id uuid.UUID) (bool, error) {
	return s.delete(ctx, id, func(ctx context.Context, tx Store) (bool, error) {
		rows, err := tx.CountRows(ctx, []uuid.UUID{id})
		if err != nil || rows[id] > 0 {
			return true, err
		}
		fillers, err := tx.Fillers(ctx, []uuid.UUID{id})
		return len(fillers[id]) > 0, err
	})
}

// delete is Delete unless kept, asked once the data set is locked, says it
// stays; it reports whether it deleted it.
func (s *Service) delete(ctx context.Context, id uuid.UUID, kept func(context.Context, Store) (bool, error)) (bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return false, err
	}
	d, c, err := s.inChannel(ctx, id)
	if err != nil {
		return false, err
	}
	if !manages(p, c, d) && !p.ActsAsAdminIn(c.ID) {
		return false, ErrForbidden
	}
	stays := false
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		d, err := tx.Lock(ctx, id)
		if err != nil {
			return err
		}
		if stays, err = kept(ctx, tx); stays || err != nil {
			return err
		}
		return s.deleteLocked(ctx, tx, d)
	})
	if stays || err != nil {
		return false, err
	}
	s.record(ctx, p, audit.DataSetDeleted, chat.ChannelTarget(d.ChannelID), map[string]string{"dataSetId": id.String()})
	return true, nil
}

// deleteLocked removes d, which the transaction has locked, with its rows
// and what waits for a person.
func (s *Service) deleteLocked(ctx context.Context, tx Store, d DataSet) error {
	if _, err := s.removeEach(ctx, tx, d, func(limit int) ([]Row, error) { return tx.RowsNotBy(ctx, d.ID, uuid.UUID{}, limit) }); err != nil {
		return err
	}
	asked, err := s.dropPending(ctx, tx, d)
	if err != nil {
		return err
	}
	if err := tx.Delete(ctx, d.ID); err != nil {
		return err
	}
	events := []Event{d.event()}
	if asked {
		events = append(events, Event{ChannelID: d.ChannelID})
	}
	return emitAll(ctx, tx, events)
}

func (s *Service) record(ctx context.Context, p identity.Principal, action audit.Action, target string, details map[string]string) {
	s.audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess, Details: details})
}
