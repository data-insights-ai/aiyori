// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mymail_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/googletest"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/mymail"
)

// gmail holds ada's mailboxes and answers only a token of her own grant
// for one (owners); it keeps drafts and sent mail.
type gmail struct {
	google.Gmail
	mails  map[string]google.Mail
	owners map[string]string
	asked  []string
	// reads counts the mails read whole: each names its attachments'
	// content anew.
	reads  int
	drafts []draft
	sent   []draft
	// labels are the mailbox's, changed the changes made.
	labels  []google.MailLabel
	changed []string
}

func (g *gmail) SendMail(_ context.Context, access, user string, raw []byte, thread string) (string, string, error) {
	g.sent = append(g.sent, draft{access: access, user: user, thread: thread, raw: raw})
	return "s-" + strconv.Itoa(len(g.sent)), cmp.Or(thread, "t-new"), nil
}

func (g *gmail) MailLabels(context.Context, string, string) ([]google.MailLabel, error) {
	return g.labels, nil
}

func (g *gmail) ModifyMail(_ context.Context, access, user, id string, thread bool, add, remove []string) error {
	g.changed = append(g.changed, fmt.Sprint(access, " ", user, " ", id, " ", thread, " +", add, " -", remove))
	return nil
}

// MailAddress is the mailbox an own token is for.
func (g *gmail) MailAddress(_ context.Context, access string) (string, error) {
	if a, ok := g.owners[access]; ok {
		return a, nil
	}
	return "", google.ErrGrantRefused
}

func (g *gmail) Mail(_ context.Context, access, user, id string) (google.Mail, error) {
	g.asked = append(g.asked, access+" "+user)
	m, ok := g.mails[id]
	if !ok || g.owners[access] != user {
		return google.Mail{}, google.ErrNotFound
	}
	g.reads++
	m.Attachments = slices.Clone(m.Attachments)
	for i := range m.Attachments {
		m.Attachments[i].FetchID = fmt.Sprint("fetch-", g.reads)
	}
	return m, nil
}

// draft is a draft kept in a mailbox.
type draft struct {
	access, user, thread string
	raw                  []byte
}

func (g *gmail) CreateDraft(_ context.Context, access, user string, raw []byte, thread string) (string, string, error) {
	g.drafts = append(g.drafts, draft{access: access, user: user, thread: thread, raw: raw})
	return "r-1", "m-draft", nil
}

func (g *gmail) SearchMail(_ context.Context, access, user, query string, limit int) ([]google.Mail, error) {
	g.asked = append(g.asked, access+" "+user)
	var out []google.Mail
	for _, m := range g.mails {
		if strings.Contains(m.Subject, query) && len(out) < limit {
			m.Text = ""
			out = append(out, m)
		}
	}
	return out, nil
}

type world struct {
	s          *mymail.Service
	kept       *googletest.Connections
	conns      *connections.Service
	google     *gmail
	ada, guest uuid.UUID
	helper     uuid.UUID
	audit      *audittest.Recorder
	sends      *limit
	admin      context.Context
}

func newWorld(t *testing.T) world {
	t.Helper()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	w := world{
		kept: googletest.NewConnections(), ada: uuid.NewV7(), guest: uuid.NewV7(), helper: uuid.NewV7(), audit: &audittest.Recorder{},
		sends: &limit{left: 2}, google: &gmail{owners: map[string]string{}, mails: map[string]google.Mail{
			"m1": {ID: "m1", ThreadID: "t1", From: google.MailAddress{Name: "Grace", Email: "grace@customer.example"},
				Subject: "Offer for 40 seats", Date: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), Text: strings.Repeat("ä", mymail.MaxText+1)},
		}},
	}
	core := google.NewService(google.Ports{
		Connections: w.kept, Gmail: w.google, Kinds: googletest.Kinds{w.helper: true}, Audit: w.audit, Senders: w.sends, Now: clock,
	})
	w.conns = connections.NewService(core)
	w.s = mymail.NewService(core, w.conns, nil)
	w.admin = identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	return w
}

// connect is Ada having connected her Google account whose mailbox is
// mailbox herself (Settings → Connectors), granting access.
func (w world) connect(t *testing.T, mailbox string, access ...google.Access) google.Connection {
	t.Helper()
	token := "own-" + strconv.Itoa(len(w.google.owners)+1)
	w.google.owners[token] = mailbox
	return w.kept.Connect(google.Connection{UserID: w.ada, Account: mailbox, Access: access}, token)
}

// A person's mail is read only once they granted it, as them and for
// them alone, cut where it is long, with a link into their Gmail.
func TestAPersonsMailIsReadAsThem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(t, "ada.drive@example.org", google.AccessDrive)
	if ok, err := w.s.Connected(t.Context(), w.ada); err != nil || ok {
		t.Fatalf("before: %v %v", ok, err)
	}
	if _, err := w.s.SearchOf(t.Context(), w.ada, "", "Offer", 5); !errors.Is(err, mymail.ErrNoMail) {
		t.Fatalf("not granted: %v", err)
	}
	w.connect(t, "ada@example.org", google.AccessPersonalMail)
	if ok, err := w.s.Connected(t.Context(), w.ada); err != nil || !ok {
		t.Fatalf("granted: %v %v", ok, err)
	}
	found, err := w.s.SearchOf(t.Context(), w.ada, "", " Offer ", 5)
	if err != nil || found.Account != "ada@example.org" || len(found.Mails) != 1 ||
		found.Mails[0].Link != "https://mail.google.com/mail/?authuser=ada%40example.org#all/m1" {
		t.Fatalf("search %+v %v", found, err)
	}
	m, err := w.s.ReadOf(t.Context(), w.ada, "", "m1")
	if err != nil || !m.Cut || len([]rune(m.Text)) != mymail.MaxText {
		t.Fatalf("read cut %v %d %v", m.Cut, len([]rune(m.Text)), err)
	}
	for _, a := range w.google.asked {
		if a != "own-2 ada@example.org" {
			t.Errorf("read as %q", a)
		}
	}
	if ok, err := w.s.Connected(t.Context(), w.guest); err != nil || ok {
		t.Errorf("someone who granted nothing: %v %v", ok, err)
	}
	if _, err := w.s.ReadOf(t.Context(), w.guest, "", "m1"); !errors.Is(err, mymail.ErrNoMail) {
		t.Errorf("guest read: %v", err)
	}
	if _, err := w.s.ReadOf(t.Context(), w.ada, "", "../m1"); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("a bad id: %v", err)
	}
	if _, err := w.s.SearchOf(t.Context(), w.ada, "", strings.Repeat("a", 501), 5); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("a long query: %v", err)
	}
}

// The person's assistant searches and reads their mail as them, and
// says which mails it read.
func TestTheAssistantReadsTheAskersMail(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	tools := mymail.NewTools(w.s)
	direct := module.AssistantToolContext{PersonID: w.ada}
	var problem *module.ToolProblem
	if _, err := tools.Call(t.Context(), direct, mymail.SearchTool, []byte(`{"query":"Offer"}`)); !errors.As(err, &problem) || !errors.Is(err, mymail.ErrNoMail) {
		t.Fatalf("before the grant: %v", err)
	}
	w.connect(t, "ada@example.org", google.AccessPersonalMail)
	got, err := tools.Call(t.Context(), direct, mymail.SearchTool, []byte(`{"query":"Offer"}`))
	if err != nil || !strings.Contains(got.Text, `"account":"ada@example.org"`) || !strings.Contains(got.Text, `"subject":"Offer for 40 seats"`) ||
		strings.Contains(got.Text, "ää") {
		t.Fatalf("search %q %v", got.Text, err)
	}
	got, err = tools.Call(t.Context(), direct, mymail.ReadTool, []byte(`{"mailId":"https://mail.google.com/mail/u/0/#inbox/m1"}`))
	if err != nil || len(got.Read) != 1 || got.Read[0].Name != "Offer for 40 seats" {
		t.Fatalf("read %+v %v", got.Read, err)
	}
}

// A person who granted their mail and drafts is read with their grant, in
// the mailbox they granted, and a reply draft is kept with it.
func TestAPersonDraftsWithTheirOwnGrant(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(t, "ada@example.org", google.AccessPersonalMail, google.AccessPersonalMailDrafts)
	if ok, err := w.s.Connected(t.Context(), w.ada); err != nil || !ok {
		t.Fatalf("own grant: %v %v", ok, err)
	}
	if on, err := w.s.Drafting(t.Context(), w.ada); err != nil || !on {
		t.Fatalf("own drafts: %v %v", on, err)
	}
	if _, err := w.s.ReadOf(t.Context(), w.ada, "", "m1"); err != nil {
		t.Fatal(err)
	}
	if got := w.google.asked; len(got) != 1 || got[0] != "own-1 ada@example.org" {
		t.Fatalf("read as %q, want her own grant", got)
	}
	w.google.mails["m1"] = google.Mail{ID: "m1", ThreadID: "t1", From: google.MailAddress{Email: "grace@customer.example"}, Subject: "Offer"}
	if _, err := w.s.Draft(t.Context(), google.Writer{PersonID: w.ada}, mymail.Outgoing{MailID: "m1", Text: "Yes."}); err != nil {
		t.Fatal(err)
	}
	if kept := w.google.drafts; len(kept) != 1 || kept[0].access != "own-1" {
		t.Fatalf("draft kept with %+v, want her own grant", kept)
	}
}

// With the grant of another Google account than the one Google vouched
// for at sign-in, Aiyori reads the mailbox that was granted.
func TestAnOwnGrantReadsTheMailboxItIsFor(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(t, "ada.private@example.net", google.AccessPersonalMail)
	if _, err := w.s.SearchOf(t.Context(), w.ada, "", "Offer", 5); err != nil {
		t.Fatal(err)
	}
	if got := w.google.asked; len(got) != 1 || got[0] != "own-1 ada.private@example.net" {
		t.Fatalf("searched as %q", got)
	}
}

// A grant Google refuses asks the person to connect the account again
// (the connectors module keeps the connection), and nothing is read.
func TestARefusedOwnGrantAsksToConnectAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	c := w.connect(t, "ada@example.org", google.AccessPersonalMail)
	w.kept.Refuse(c)
	if _, err := w.s.SearchOf(t.Context(), w.ada, "", "Offer", 5); !google.IsNotConnected(err) {
		t.Fatalf("refused: %v", err)
	}
	if len(w.google.asked) != 0 {
		t.Errorf("read anyway: %q", w.google.asked)
	}
}

// A person with two Google accounts reads the one named, their first
// with mail without a name, and is told the accounts they may name.
func TestAPersonReadsTheMailboxTheyName(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(t, "ada@example.org", google.AccessDrive)
	w.connect(t, "ada.private@example.net", google.AccessPersonalMail)
	w.connect(t, "ada.club@example.net", google.AccessPersonalMail)
	if found, err := w.s.SearchOf(t.Context(), w.ada, "", "Offer", 5); err != nil || found.Account != "ada.private@example.net" {
		t.Fatalf("first with mail: %+v %v", found, err)
	}
	if found, err := w.s.SearchOf(t.Context(), w.ada, "Ada.Club@example.net", "Offer", 5); err != nil || found.Account != "ada.club@example.net" {
		t.Fatalf("named: %+v %v", found, err)
	}
	_, err := w.s.SearchOf(t.Context(), w.ada, "ada@example.org", "Offer", 5)
	if !errors.Is(err, google.ErrInvalidInput) || !strings.Contains(err.Error(), "ada.club@example.net") {
		t.Errorf("an account without mail: %v", err)
	}
	got, err := mymail.NewTools(w.s).Call(t.Context(), module.AssistantToolContext{PersonID: w.ada}, mymail.ReadTool,
		[]byte(`{"mailId":"https://mail.google.com/mail/?authuser=ada.club%40example.net#all/m1"}`))
	if err != nil || !strings.Contains(got.Text, `"account":"ada.club@example.net"`) {
		t.Errorf("a link of the other mailbox: %q %v", got.Text, err)
	}
}

// A draft is written in the account the mail was read in: with mail
// granted in one account but drafts only in another, no draft goes into
// a mailbox through the other account.
func TestADraftComesFromTheGrantTheMailWasReadWith(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(t, "ada@example.org", google.AccessPersonalMail)
	w.connect(t, "ada.private@example.net", google.AccessPersonalMailDrafts)
	if on, err := w.s.Drafting(t.Context(), w.ada); err != nil || on {
		t.Fatalf("drafting: %v %v", on, err)
	}
	if _, err := w.s.Draft(t.Context(), google.Writer{PersonID: w.ada}, mymail.Outgoing{MailID: "m1", Text: "Yes."}); !errors.Is(err, mymail.ErrNoDrafts) {
		t.Fatalf("draft: %v", err)
	}
	if len(w.google.drafts) != 0 {
		t.Errorf("kept %+v", w.google.drafts)
	}
}

// limit allows left more.
type limit struct{ left int }

func (l *limit) Allow(context.Context, string) (bool, time.Duration, error) {
	l.left--
	return l.left >= 0, time.Minute, nil
}
