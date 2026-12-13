// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package mymail is a person's own mail, read in their name for them
// alone, with the access they granted themselves (connections.ReachFor,
// AccessPersonalMail). It searches
// it with Gmail's query language and reads one mail (service.go), a
// thread and a file's text (thread.go), and
// offers the tools the person's assistant reads it with (tools.go).
// Aiyori keeps no copy of the mailbox: what is read stays only in what
// it went into (the assistant's answer, a quote a person posts, a run
// waiting for a confirmation); Gmail stays the mail client.
package mymail

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive"
)

// MaxResults is the most mails a search answers with.
const MaxResults = 25

// MaxText is the most characters of a mail's text given.
const MaxText = 100_000

// maxQuery bounds a search, in characters.
const maxQuery = 500

// ErrNoMail: none of the person's accounts lets Aiyori read their mail.
var ErrNoMail = fmt.Errorf("%w: connect your Google account with its mail under Settings → Connectors first", google.ErrConflict)

// Service reads a person's mail on the module's facade.
type Service struct {
	*google.Service
	conns *connections.Service
	ex    drive.Extractor
}

// NewService returns the part on the facade, the people's connections
// and the reader of files' text (Drive's).
func NewService(core *google.Service, conns *connections.Service, ex drive.Extractor) *Service {
	return &Service{Service: core, conns: conns, ex: ex}
}

// Mail is a mail as the person reads it: where it opens in Gmail, its
// text cut at MaxText (Cut) when read.
type Mail struct {
	google.Mail
	Link string
	Cut  bool
	// Account is the mailbox it is in.
	Account string
}

// Connected says whether the person granted their mail.
func (s *Service) Connected(ctx context.Context, person uuid.UUID) (bool, error) {
	return s.granted(ctx, person, google.AccessPersonalMail)
}

// Drafting says whether Aiyori may put reply drafts into the person's
// Gmail (Draft): the account their mail is read in by default grants
// drafts too. A reply draft is written in the account its mail is read
// in (ReachLike): never one account's mail answered in another's mailbox.
func (s *Service) Drafting(ctx context.Context, person uuid.UUID) (bool, error) {
	if s.Gmail == nil {
		return false, nil
	}
	c, err := s.conns.Connection(ctx, person, "", google.AccessPersonalMail)
	if google.IsNotConnected(err) {
		return false, nil
	}
	return err == nil && c.Holds(google.AccessPersonalMailDrafts), err
}

func (s *Service) granted(ctx context.Context, person uuid.UUID, a google.Access) (bool, error) {
	if s.Gmail == nil {
		return false, nil
	}
	return s.conns.Grants(ctx, person, a)
}

// Search finds the caller's mails by a Gmail query, newest first. A
// search by API key is audited, by how many it found, never what.
func (s *Service) Search(ctx context.Context, account, query string) (Found, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Found{}, err
	}
	out, err := s.SearchOf(ctx, p.UserID, account, query, MaxResults)
	if err == nil && p.ViaKey() {
		s.Record(ctx, audit.MyMailSearched, "users/"+p.UserID.String(), map[string]string{"found": strconv.Itoa(len(out.Mails))})
	}
	return out, err
}

// Found is what a search found, and the mailbox it searched.
type Found struct {
	Account string
	Mails   []Mail
}

// SearchOf is Search for person, at most limit, for their assistant.
func (s *Service) SearchOf(ctx context.Context, person uuid.UUID, account, query string, limit int) (Found, error) {
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > maxQuery {
		return Found{}, google.Invalid("q", "at most 500 characters")
	}
	var out Found
	err := s.with(ctx, person, account, func(g google.Gmail, access, address string) error {
		out.Account = address
		found, err := g.SearchMail(ctx, access, address, query, min(max(limit, 1), MaxResults))
		for _, m := range found {
			out.Mails = append(out.Mails, Mail{Mail: m, Link: link(address, m.ID), Account: address})
		}
		return err
	})
	return out, err
}

// Read is one of the caller's mails with its text. A read by API key is
// audited by the mail's id, never its content.
func (s *Service) Read(ctx context.Context, account, id string) (Mail, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Mail{}, err
	}
	out, err := s.ReadOf(ctx, p.UserID, account, id)
	if err == nil && p.ViaKey() {
		s.Record(ctx, audit.MyMailRead, "users/"+p.UserID.String(), map[string]string{"mailId": out.ID})
	}
	return out, err
}

// ReadOf is Read for person, for their assistant.
func (s *Service) ReadOf(ctx context.Context, person uuid.UUID, account, id string) (Mail, error) {
	if err := checkID("mailId", id); err != nil {
		return Mail{}, err
	}
	var out Mail
	err := s.with(ctx, person, account, func(g google.Gmail, access, address string) error {
		m, err := g.Mail(ctx, access, address, id)
		if err != nil {
			return err
		}
		out = Mail{Mail: m, Link: link(address, m.ID), Account: address}
		if utf8.RuneCountInString(out.Text) > MaxText {
			out.Text, out.Cut = string([]rune(out.Text)[:MaxText]), true
		}
		return nil
	})
	return out, err
}

// with runs fn with Gmail, a token acting as person and their address.
func (s *Service) with(ctx context.Context, person uuid.UUID, account string, fn func(g google.Gmail, access, address string) error) error {
	return s.withReach(ctx, person, account, func(g google.Gmail, r connections.Reach, address string) error {
		return fn(g, r.Access, address)
	})
}

// withReach runs fn with Gmail, the grant that reads person's mail and
// the address of the mailbox they granted. A token Google refuses is
// ErrNotConnected: the person connects the account again.
func (s *Service) withReach(ctx context.Context, person uuid.UUID, account string, fn func(g google.Gmail, r connections.Reach, address string) error) error {
	g := s.Gmail
	if g == nil {
		return ErrNoMail
	}
	r, ok, err := s.conns.ReachFor(ctx, person, google.AccessPersonalMail, account)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoMail
	}
	address, err := g.MailAddress(ctx, r.Access)
	if err != nil {
		return refused(err)
	}
	return refused(fn(g, r, address))
}

// refused turns Google refusing the person's token into
// ErrNotConnected, which asks them to connect the account again.
func refused(err error) error {
	if errors.Is(err, google.ErrGrantRefused) {
		return google.ErrNotConnected
	}
	return err
}

// link opens a mail in Gmail, in the person's account.
func link(address, id string) string {
	return "https://mail.google.com/mail/?authuser=" + url.QueryEscape(address) + "#all/" + url.PathEscape(id)
}

// checkID refuses what is no Gmail message or thread id.
func checkID(field, id string) error {
	if id == "" || len(id) > 64 || strings.ContainsFunc(id, func(r rune) bool { return !idRune(r) }) {
		return google.Invalid(field, "a Gmail id as a search gives it")
	}
	return nil
}

func idRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}
