// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package waiting

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Service lists what waits for the caller from every source and hands a
// decision to the source that keeps the proposal.
type Service struct {
	sources func() []Source
}

// New returns the part without sources; SetSources gives them.
func New() *Service {
	return &Service{sources: func() []Source { return nil }}
}

// SetSources sets the modules' sources, asked each time: the api binds
// them once every module is built, and leaves out the modules that are
// switched off.
func (s *Service) SetSources(sources func() []Source) { s.sources = sources }

// Filter narrows the list to one kind and one conversation; zero values
// match every one.
type Filter struct {
	Kind      Kind
	ChannelID uuid.UUID
}

// Page is a page of proposals and the cursor of the next, empty after the
// last.
type Page struct {
	Items []Proposal
	Next  string
}

// List is a page of the caller's proposals, oldest first, behind cursor
// (empty for the first page), of every source that keeps f's kind.
func (s *Service) List(ctx context.Context, f Filter, cursor string, limit int) (Page, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Page{}, err
	}
	limit = paging.Limit(limit)
	after, err := decodeCursor(cursor)
	if err != nil {
		return Page{}, err
	}
	var all []Proposal
	for _, src := range s.sources() {
		for _, kind := range src.Kinds() {
			if f.Kind != "" && f.Kind != kind {
				continue
			}
			items, err := fill(covered(ctx, src, false, false), p, src, Listing{Kind: kind, ChannelID: f.ChannelID, After: after, Limit: limit + 1})
			if err != nil {
				return Page{}, fmt.Errorf("list proposals of kind %s: %w", kind, err)
			}
			all = append(all, items...)
		}
	}
	slices.SortFunc(all, func(a, b Proposal) int {
		ka, kb := KeyOf(a), KeyOf(b)
		switch {
		case ka.Before(kb):
			return -1
		case kb.Before(ka):
			return 1
		}
		return 0
	})
	if len(all) <= limit {
		return Page{Items: orEmpty(all)}, nil
	}
	return Page{Items: all[:limit], Next: encodeCursor(KeyOf(all[limit-1]))}, nil
}

// fill is up to l.Limit of src's proposals the caller reaches: a key
// limited to channels drops some of a page, so it reads on behind the
// page until it has enough or the source has no more (a short page).
func fill(ctx context.Context, p identity.Principal, src Source, l Listing) ([]Proposal, error) {
	var kept []Proposal
	for {
		page, err := src.Waiting(ctx, l)
		if err != nil {
			return nil, err
		}
		kept = append(kept, reachable(p, page)...)
		if len(page) < l.Limit || len(kept) >= l.Limit {
			return kept, nil
		}
		last := KeyOf(page[len(page)-1])
		l.After = &last
	}
}

// reachable are the items a key limited to channels reaches: a proposal
// in no conversation (a skill) reaches none.
func reachable(p identity.Principal, items []Proposal) []Proposal {
	if !p.Limited() {
		return items
	}
	return slices.DeleteFunc(items, func(it Proposal) bool { return !reaches(p, it) })
}

func reaches(p identity.Principal, it Proposal) bool {
	return !p.Limited() || it.ChannelID != (uuid.UUID{}) && p.Reaches(it.ChannelID)
}

func orEmpty(items []Proposal) []Proposal {
	if items == nil {
		return []Proposal{}
	}
	return items
}

// find is the proposal of id the caller decides, with its source;
// notify.ErrNotFound when no source keeps one.
func (s *Service) find(ctx context.Context, id uuid.UUID) (Proposal, Source, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Proposal{}, nil, err
	}
	decide, _ := ctx.Value(decidingKey{}).(bool)
	for _, src := range s.sources() {
		it, ok, err := src.Proposal(covered(ctx, src, decide, false), id)
		if err != nil {
			return Proposal{}, nil, err
		}
		if ok && reaches(p, it) {
			return it, src, nil
		}
	}
	return Proposal{}, nil, notify.ErrNotFound
}

// Get is one proposal the caller decides, with everything to decide it.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Proposal, error) {
	it, _, err := s.find(ctx, id)
	return it, err
}

// Accept hands the caller's yes, with the kind's edits as JSON (nil for
// none), to the module that keeps the proposal, and returns its kind and
// what the module made.
func (s *Service) Accept(ctx context.Context, id uuid.UUID, edits []byte) (Kind, any, error) {
	it, src, err := s.decidable(ctx, id)
	if err != nil {
		return "", nil, err
	}
	// Edits are the caller's own content (a message's text, a skill's
	// files): proposals:write does not stand in for the module's write
	// scope that writes them.
	made, err := src.Accept(covered(ctx, src, true, edits != nil), it, edits)
	return it.Kind, made, err
}

// Reject hands the caller's no to the module that keeps the proposal.
func (s *Service) Reject(ctx context.Context, id uuid.UUID) error {
	it, src, err := s.decidable(ctx, id)
	if err != nil {
		return err
	}
	return src.Reject(covered(ctx, src, true, false), it)
}

func (s *Service) decidable(ctx context.Context, id uuid.UUID) (Proposal, Source, error) {
	it, src, err := s.find(context.WithValue(ctx, decidingKey{}, true), id)
	if err == nil && !it.Decidable {
		err = fmt.Errorf("%w: a %s is decided %s", notify.ErrConflict, it.Kind, cmp.Or(it.DecidedWhere, "where it waits"))
	}
	return it, src, err
}

// The cursor is the last item's Key, base64 of "proposals.<nanos>.<id>",
// so a cursor of another list is refused.
const cursorList = "proposals"

func encodeCursor(k Key) string {
	return base64.RawURLEncoding.EncodeToString([]byte(cursorList + "." + strconv.FormatInt(k.At.UnixNano(), 10) + "." + k.ID.String()))
}

func decodeCursor(cursor string) (*Key, error) {
	if cursor == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	parts := strings.Split(string(raw), ".")
	if err != nil || len(parts) != 3 || parts[0] != cursorList {
		return nil, paging.InvalidCursor(notify.ErrInvalidInput)
	}
	nanos, nErr := strconv.ParseInt(parts[1], 10, 64)
	id, idErr := uuid.Parse(parts[2])
	if nErr != nil || idErr != nil {
		return nil, paging.InvalidCursor(notify.ErrInvalidInput)
	}
	return &Key{At: time.Unix(0, nanos).UTC(), ID: id}, nil
}

// decidingKey marks a lookup for a decision, which proposals:write
// covers.
type decidingKey struct{}

// covered is ctx with the API key's proposals scopes standing in for
// src's own: proposals:read for what it reads, and to decide
// proposals:write for what it reads and writes, but for the edits of
// an acceptance, the caller's own content, which need the module's own
// write scope. A key holding a module's
// own scope reaches that module's kinds, and one that may decide them
// finds them; a session is unchanged.
func covered(ctx context.Context, src Source, decide, edited bool) context.Context {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || !p.ViaKey() {
		return ctx
	}
	sc := src.Scopes()
	var add []string
	// Who may decide a kind finds what they decide, as the modules' own
	// operations let a key with their write scope before.
	decides := decide && (p.Allows(identity.ScopeProposalsWrite) || slices.ContainsFunc(sc.Write, p.Allows))
	if p.Allows(identity.ScopeProposalsRead) || decides {
		add = append(add, sc.Read...)
	}
	if decide && p.Allows(identity.ScopeProposalsWrite) && !edited {
		add = append(add, sc.Write...)
	}
	if len(add) == 0 {
		return ctx
	}
	p.Scopes = append(slices.Clone(p.Scopes), add...)
	return identity.WithPrincipal(ctx, p)
}
