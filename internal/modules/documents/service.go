// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Service is what the module does. Every method but those for a person's
// data acts for the caller in the context (identity.PrincipalFrom).
type Service struct {
	store    Store
	chat     Chat
	accounts Accounts
	commits  Limiter
	audit    Audit
	live     *LiveBlocks
	// language is the workspace's, for the text of a new channel document.
	language func(context.Context) (string, error)
	records  Records
	demo     bool
	ceilings Limits
	now      func() time.Time
	logger   *slog.Logger
}

// Option changes how a Service is built.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithCeilings sets the operator's ceilings.
func WithCeilings(l Limits) Option { return func(s *Service) { s.ceilings = l } }

// WithLimiter bounds each person's commits; without it nothing does.
func WithLimiter(l Limiter) Option { return func(s *Service) { s.commits = l } }

// WithLogger makes the service log to logger what it passes over.
func WithLogger(logger *slog.Logger) Option { return func(s *Service) { s.logger = logger } }

// WithLiveBlocks sets the kinds of live block documents hold; without it
// they hold none.
func WithLiveBlocks(b *LiveBlocks) Option { return func(s *Service) { s.live = b } }

// WithLanguage reads the workspace's language; without it new channel
// documents are in English.
func WithLanguage(of func(context.Context) (string, error)) Option {
	return func(s *Service) { s.language = of }
}

// NewService builds the service on its store, chat, the accounts and the
// audit log.
func NewService(store Store, chats Chat, accounts Accounts, log Audit, opts ...Option) *Service {
	s := &Service{
		store: store, chat: chats, accounts: accounts, audit: log, ceilings: DefaultCeilings, live: NewLiveBlocks(nil), now: time.Now, logger: slog.Default(),
		language: func(context.Context) (string, error) { return "", nil },
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// manages reports whether p owns the conversation or acts as admin there. A
// direct conversation has no owner: each of its people manages it.
func manages(p identity.Principal, c chat.ChannelView) bool {
	return c.Role == chat.RoleOwner || c.Kind == chat.KindDirect && c.Role != "" || p.ActsAsAdminIn(c.ID)
}

// writable is the conversation, once the caller may write documents in it:
// whoever may post there, and nowhere the server cannot read.
func (s *Service) writable(ctx context.Context, channelID uuid.UUID) (chat.ChannelView, error) {
	c, err := s.chat.DocumentsChannel(ctx, channelID)
	if err != nil {
		return chat.ChannelView{}, err
	}
	if c.Encrypted {
		return chat.ChannelView{}, errSealed
	}
	return c, s.chat.CanPost(ctx, channelID, chat.NewMessage{})
}

// Writable refuses a conversation the caller may not write documents in.
func (s *Service) Writable(ctx context.Context, channelID uuid.UUID) error {
	_, err := s.writable(ctx, channelID)
	return err
}

// readable is the document, once the caller reads its conversation.
func (s *Service) readable(ctx context.Context, id uuid.UUID) (Document, chat.ChannelView, error) {
	d, err := s.store.Document(ctx, id)
	if err != nil {
		return Document{}, chat.ChannelView{}, err
	}
	c, err := s.chat.DocumentChannel(ctx, d.MessageID)
	if chat.Unreadable(err) {
		return Document{}, chat.ChannelView{}, ErrNotFound
	}
	return d, c, err
}

// editable is the document, once the caller may write in it.
func (s *Service) editable(ctx context.Context, id uuid.UUID) (Document, error) {
	d, _, err := s.readable(ctx, id)
	if err != nil {
		return Document{}, err
	}
	_, err = s.writable(ctx, d.ChannelID)
	return d, err
}

// Document is a document without its text for a caller who reads its
// conversation.
func (s *Service) Document(ctx context.Context, id uuid.UUID) (Document, error) {
	d, _, err := s.readable(ctx, id)
	return d, err
}

// Text is a document with its text; a sealed one's is empty.
type Text struct {
	Document
	Tree engine.Doc
}

// Get is a document with its text for a caller who reads its conversation.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Text, error) {
	_, c, err := s.readable(ctx, id)
	if err != nil {
		return Text{}, err
	}
	d, tree, err := s.read(ctx, id)
	if err == nil && c.Encrypted {
		d, err = s.sealing(ctx, d)
	}
	return Text{Document: d, Tree: tree}, err
}

// read is a document with its tree, both of one version; it checks no
// caller.
func (s *Service) read(ctx context.Context, id uuid.UUID) (Document, engine.Doc, error) {
	d, state, err := s.store.State(ctx, id)
	if err != nil {
		return Document{}, engine.Doc{}, err
	}
	if state.Schema > SchemaVersion {
		return Document{}, engine.Doc{}, ErrNewer
	}
	tree, err := engine.Read(state.Tree)
	return d, tree, err
}

// List pages through a conversation's documents, the newest first.
func (s *Service) List(ctx context.Context, channelID, before uuid.UUID, limit int) (chat.Page[Document], error) {
	c, err := s.chat.DocumentsChannel(ctx, channelID)
	if err != nil {
		return chat.Page[Document]{}, err
	}
	limit = paging.Limit(limit)
	items, err := s.store.Of(ctx, channelID, before, limit+1)
	if err == nil && c.Encrypted {
		items, err = s.sealings(ctx, items)
	}
	if err != nil || len(items) <= limit {
		return chat.Page[Document]{Items: items}, err
	}
	return chat.Page[Document]{Items: items[:limit], Next: items[limit-1].ID}, nil
}

// Rename gives a document another title.
func (s *Service) Rename(ctx context.Context, id uuid.UUID, raw string) (Document, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Document{}, err
	}
	name, err := title(raw)
	if err != nil {
		return Document{}, err
	}
	d, err := s.editable(ctx, id)
	if err != nil {
		return Document{}, err
	}
	if err := s.renames(ctx, p.UserID, d.ChannelID, name); err != nil {
		return Document{}, err
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var err error
		if d, err = tx.Rename(ctx, id, name, p.UserID, s.now()); err != nil {
			return err
		}
		return tx.Emit(ctx, d.event(Renamed))
	})
	return d, err
}

// Delete removes a document with its commits, versions and comments, its
// message and the message's thread; for whoever created it and who manages
// the conversation, never an agent. ErrKept while a legal hold covers it.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.delete(ctx, id, time.Time{})
	return err
}

// DeleteUntouched is Delete for a document that is as its creator left it
// at written, its UpdatedAt then. One someone changed or renamed since,
// replied to or made the channel's stays: false.
func (s *Service) DeleteUntouched(ctx context.Context, id uuid.UUID, written time.Time) (bool, error) {
	return s.delete(ctx, id, written)
}

// Since is a document as it reads now and whether nobody touched it since
// it was written.
type Since struct {
	Title, Markdown string
	UpdatedAt       time.Time
	Untouched       bool
}

// SinceWritten reads a document its creator left at written, its UpdatedAt
// then: Untouched is what DeleteUntouched would delete.
func (s *Service) SinceWritten(ctx context.Context, id uuid.UUID, written time.Time) (Since, error) {
	t, err := s.Get(ctx, id)
	if err != nil {
		return Since{}, err
	}
	touched := t.ChannelDocument
	if !touched {
		touched, err = s.touched(ctx, t.Document, written)
	}
	return Since{Title: t.Title, UpdatedAt: t.UpdatedAt, Markdown: s.Markdown(t.Tree), Untouched: !touched}, err
}

// CheckRewrite refuses what Rewrite would, writing nothing.
func (s *Service) CheckRewrite(ctx context.Context, id uuid.UUID, title, markdown string) error {
	if _, err := s.editable(ctx, id); err != nil {
		return err
	}
	return s.CheckDocument(ctx, NewDocument{Title: title, Markdown: markdown})
}

// Rewrite gives a document another title and text in the place of its
// own, as the caller. ErrChanged is one that changed since written, its
// UpdatedAt when the caller read it, or that someone writes in meanwhile.
// A failure puts the title back and returns the document, unless someone
// wrote in it since; ErrNotUndone comes with a title that could not be.
func (s *Service) Rewrite(ctx context.Context, id uuid.UUID, written time.Time, title, markdown string) (Document, error) {
	t, err := s.Get(ctx, id)
	if err != nil {
		return Document{}, err
	}
	if !t.UpdatedAt.Equal(written) {
		return Document{}, ErrChanged
	}
	edits := []BlockEdit{{Op: OpAppend, Markdown: markdown}}
	for i, b := range s.Outline(t.Tree) {
		if i == 0 {
			edits = []BlockEdit{{Op: OpReplace, Block: b.Name, Markdown: markdown}}
			continue
		}
		edits = append(edits, BlockEdit{Op: OpReplace, Block: b.Name})
	}
	named := t.Document
	if title != t.Title {
		if named, err = s.Rename(ctx, id, title); err != nil {
			return Document{}, err
		}
	}
	e, err := s.Edit(ctx, NewEdit{DocumentID: id, Ref: uuid.NewV7(), Edits: edits})
	switch {
	case err == nil:
		return e.Document, nil
	case e.InEffect: // written, and then not read again
		return Document{}, errors.Join(err, ErrNotUndone)
	case title == t.Title:
		return Document{}, err
	}
	back, undo := s.titleBack(context.WithoutCancel(ctx), named, t.Title)
	return back, errors.Join(err, undo)
}

// delete is Delete, for a document untouched since written alone unless
// that is zero; false for one that stays.
func (s *Service) delete(ctx context.Context, id uuid.UUID, written time.Time) (bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return false, err
	}
	d, err := s.deletable(ctx, p, id)
	if err != nil {
		return false, err
	}
	// Read anew under its lock: it may have become the channel's since. The
	// document's row is locked before its messages, as
	// everywhere.
	touched := false
	deleted, err := s.unlessHeld(ctx, id, func(ctx context.Context, tx Store, now Document) error {
		var err error
		touched, err = s.deleteLocked(ctx, tx, now, written)
		return err
	})
	if err != nil || touched {
		return false, err
	}
	if !deleted { // another delete came first
		return false, ErrNotFound
	}
	s.record(ctx, p, audit.DocumentDeleted, chat.ChannelTarget(d.ChannelID), map[string]string{"documentId": id.String()})
	return true, nil
}

// deletable is a document p may delete.
func (s *Service) deletable(ctx context.Context, p identity.Principal, id uuid.UUID) (Document, error) {
	d, c, err := s.readable(ctx, id)
	if err != nil {
		return d, err
	}
	if d.CreatedBy != p.UserID && !manages(p, c) {
		return d, ErrForbidden
	}
	kinds, err := s.accounts.Kinds(ctx, []uuid.UUID{p.UserID})
	if err != nil {
		return d, err
	}
	if kinds[p.UserID] != identity.KindPerson {
		return d, fmt.Errorf("%w: a person deletes a document", ErrForbidden)
	}
	return d, nil
}

// deleteLocked deletes d, whose row is locked, with its message and
// thread. One touched since written, unless that is zero, stays: true and
// errSkip.
func (s *Service) deleteLocked(ctx context.Context, tx Store, d Document, written time.Time) (bool, error) {
	if d.ChannelDocument && !written.IsZero() {
		return true, errSkip
	}
	if d.ChannelDocument {
		return false, fmt.Errorf("%w: this is the channel's document; make another one that first", ErrConflict)
	}
	// A reply under way that a hold covers was not seen yet. Asked before
	// anything goes: chat audits each message as soon as it removed it.
	free, err := s.records.LockThread(ctx, d.MessageID)
	if err != nil {
		return false, err
	}
	if !free {
		return false, ErrKept
	}
	touched, err := s.touched(ctx, d, written)
	if err != nil {
		return false, err
	}
	if touched {
		return true, errSkip
	}
	if err := tx.Delete(ctx, d.ID); err != nil {
		return false, err
	}
	if err := s.chat.Remove(ctx, d.MessageID); err != nil && !errors.Is(err, chat.ErrNotFound) {
		return false, err
	}
	return false, tx.Emit(ctx, d.event(Deleted))
}

// touched reports whether someone changed d since written or replied to
// it, asked while both are locked; never for the zero time.
func (s *Service) touched(ctx context.Context, d Document, written time.Time) (bool, error) {
	if written.IsZero() {
		return false, nil
	}
	if !d.UpdatedAt.Equal(written) {
		return true, nil
	}
	views, _, err := s.chat.MessagesByID(ctx, []uuid.UUID{d.MessageID})
	return len(views) == 1 && views[0].Thread.Replies > 0, err
}

// To implements chat.Attached: a document lives by its message.
func (s *Service) To(ctx context.Context, messageID uuid.UUID) (bool, error) {
	return s.store.ByMessage(ctx, messageID)
}

func (s *Service) record(ctx context.Context, p identity.Principal, action audit.Action, target string, details map[string]string) {
	s.audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess, Details: details})
}

// errMoved is a commit that another one came before; it is worked out anew.
var errMoved = errors.New("documents: another commit came first")
