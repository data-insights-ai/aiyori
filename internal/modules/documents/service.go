// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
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
}

// Option changes how a Service is built.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithCeilings sets the operator's ceilings.
func WithCeilings(l Limits) Option { return func(s *Service) { s.ceilings = l } }

// WithLimiter bounds each person's commits; without it nothing does.
func WithLimiter(l Limiter) Option { return func(s *Service) { s.commits = l } }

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
		store: store, chat: chats, accounts: accounts, audit: log, ceilings: DefaultCeilings, live: NewLiveBlocks(nil), now: time.Now,
		language: func(context.Context) (string, error) { return "", nil },
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Create posts a new document's message as the caller and keeps the empty
// document with it, both or neither.
func (s *Service) Create(ctx context.Context, channelID uuid.UUID, raw string) (Text, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Text{}, err
	}
	name, err := title(raw)
	if err != nil {
		return Text{}, err
	}
	_, pol, err := s.mayCreate(ctx, p, channelID)
	if err != nil {
		return Text{}, err
	}
	d, err := s.create(ctx, p, channelID, name, engine.Empty(), pol, nil)
	return Text{Document: d, Tree: engine.Empty()}, err
}

// create posts the message of a new document and keeps it with the text;
// then, if any, changes it in the same transaction.
func (s *Service) create(
	ctx context.Context, p identity.Principal, channelID uuid.UUID, name string, text engine.Doc, pol Policy,
	then func(context.Context, Store, Document) (Document, error),
) (Document, error) {
	tree, err := text.JSON()
	if err != nil {
		return Document{}, fmt.Errorf("documents: write a new document: %w", err)
	}
	now := s.now()
	d := Document{
		ID: uuid.NewV7(), ChannelID: channelID, Title: name, CreatedBy: p.UserID, UpdatedBy: p.UserID, CreatedAt: now, UpdatedAt: now,
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		// A title is no message of its own: it mentions nobody.
		m, err := s.chat.Post(ctx, channelID, chat.NewMessage{Markdown: mentions.Escape(name)})
		if err != nil {
			return err
		}
		d.MessageID = m.ID
		if err := tx.Insert(ctx, d, State{Schema: SchemaVersion, Tree: tree}, pol.Limits.PerConversation); err != nil {
			return err
		}
		if then != nil {
			if d, err = then(ctx, tx, d); err != nil {
				return err
			}
		}
		return tx.Emit(ctx, d.event(Created))
	})
	if err != nil {
		return Document{}, err
	}
	s.record(ctx, p, audit.DocumentCreated, chat.ChannelTarget(channelID), map[string]string{"documentId": d.ID.String()})
	return d, nil
}

// mayCreate is the conversation and the policy as it applies, once it lets p create a document
// in the conversation.
func (s *Service) mayCreate(ctx context.Context, p identity.Principal, channelID uuid.UUID) (chat.ChannelView, Policy, error) {
	c, err := s.writable(ctx, channelID)
	if err != nil {
		return chat.ChannelView{}, Policy{}, err
	}
	pol, err := s.creating(ctx, p, c)
	return c, pol, err
}

// creating is the policy as it applies, once it lets p create a document in
// c.
func (s *Service) creating(ctx context.Context, p identity.Principal, c chat.ChannelView) (Policy, error) {
	pol, err := s.effective(ctx)
	if err != nil {
		return Policy{}, err
	}
	if pol.Creators == CreatorsManagers && !manages(p, c) {
		return Policy{}, fmt.Errorf("%w: the workspace's policy lets the conversation's owners and admins alone create documents", ErrForbidden)
	}
	return pol, nil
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
		return chat.ChannelView{}, fmt.Errorf("%w: only the members' devices write in an end-to-end encrypted conversation's documents", ErrConflict)
	}
	return c, s.chat.CanPost(ctx, channelID, chat.NewMessage{})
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
	if _, err := s.editable(ctx, id); err != nil {
		return Document{}, err
	}
	var d Document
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
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	d, c, err := s.readable(ctx, id)
	if err != nil {
		return err
	}
	if d.CreatedBy != p.UserID && !manages(p, c) {
		return ErrForbidden
	}
	kinds, err := s.accounts.Kinds(ctx, []uuid.UUID{p.UserID})
	if err != nil {
		return err
	}
	if kinds[p.UserID] != identity.KindPerson {
		return fmt.Errorf("%w: a person deletes a document", ErrForbidden)
	}
	// Read anew under its lock: it may have become the channel's since. The
	// document's row is locked before its messages, as
	// everywhere.
	deleted, err := s.unlessHeld(ctx, id, func(ctx context.Context, tx Store, now Document) error {
		if now.ChannelDocument {
			return fmt.Errorf("%w: this is the channel's document; make another one that first", ErrConflict)
		}
		// A reply under way that a hold covers was not seen yet. Asked before
		// anything goes: chat audits each message as soon as it removed it.
		free, err := s.records.LockThread(ctx, d.MessageID)
		if err != nil {
			return err
		}
		if !free {
			return ErrKept
		}
		if err := tx.Delete(ctx, id); err != nil {
			return err
		}
		if err := s.chat.Remove(ctx, d.MessageID); err != nil && !errors.Is(err, chat.ErrNotFound) {
			return err
		}
		return tx.Emit(ctx, d.event(Deleted))
	})
	if err != nil {
		return err
	}
	if !deleted { // another delete came first
		return ErrNotFound
	}
	s.record(ctx, p, audit.DocumentDeleted, chat.ChannelTarget(d.ChannelID), map[string]string{"documentId": id.String()})
	return nil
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
