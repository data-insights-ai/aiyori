// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accountmail_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/accountmail"
)

// pending is identity's notices in memory: Send hands each of a person's
// to send and keeps what each send answered.
type pending struct {
	notices  []identity.Notice
	answered map[uuid.UUID]error
}

func (p *pending) Send(ctx context.Context, userID uuid.UUID, send func(context.Context, identity.Notice) error, maxAttempts int) error {
	if maxAttempts != accountmail.MaxAttempts {
		return errors.New("not the worker's attempts")
	}
	var failed error
	for _, n := range p.notices {
		if n.UserID == userID {
			p.answered[n.ID] = send(ctx, n)
			failed = errors.Join(failed, p.answered[n.ID])
		}
	}
	return failed
}

func newService(o *deliverytest.Outside, notices ...identity.Notice) (*accountmail.Service, *pending) {
	p := &pending{notices: notices, answered: map[uuid.UUID]error{}}
	return accountmail.NewService(delivery.NewService(delivery.Ports{
		Mail: o.Mailer(), Directory: o, PublicURL: "https://chat.example",
	}), p), p
}

func notice(userID uuid.UUID, kind identity.NoticeKind, name, previous string) identity.Notice {
	return identity.Notice{ID: uuid.New(), UserID: userID, Kind: kind, Name: name, Previous: previous}
}

// A recovery link goes to the account's address and an invitation's to
// the address invited, each in its person's language, at once.
func TestALinkGoesToItsAddress(t *testing.T) {
	o := deliverytest.NewOutside()
	bob, ada := uuid.New(), uuid.New()
	o.Contacts[bob] = delivery.Contact{Email: "bob@example.org", Language: "de"}
	o.Languages[ada] = "es"
	s, _ := newService(o)
	until := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	if err := s.Recovery(t.Context(), bob, "https://chat.example/join#token", until); err != nil {
		t.Fatal(err)
	}
	if err := s.Invitation(t.Context(), ada, "carol@example.org", "https://chat.example/join#new", until); err != nil {
		t.Fatal(err)
	}
	mailed := o.Mailed()
	if len(mailed) != 2 || mailed[0].To != "bob@example.org" || !strings.Contains(mailed[0].Text, "join#token") ||
		!strings.Contains(mailed[0].Text, "2026-12-09 10:00") || !strings.Contains(mailed[0].Subject, "Konto bei Aiyori") {
		t.Errorf("recovery %+v, want German to Bob with the link and its end", mailed)
	}
	if len(mailed) == 2 && (mailed[1].To != "carol@example.org" || !strings.Contains(mailed[1].Text, "join#new") ||
		!strings.Contains(mailed[1].Subject, "invitado")) {
		t.Errorf("invitation %+v, want Spanish, the inviter's language, to Carol", mailed[1])
	}
	o.MailFails = true
	if err := s.Recovery(t.Context(), bob, "https://chat.example/join#token", until); err == nil {
		t.Error("a failed recovery mail reported no error")
	}
	o.MailFails = false
	o.Mailing = func(delivery.Mail) error { return fmt.Errorf("%w: 550 no such user", delivery.ErrRefused) }
	if err := s.Invitation(t.Context(), ada, "nobody@example.org", "https://chat.example/join#x", until); !errors.Is(err, identity.ErrNoRecipient) {
		t.Errorf("a refused address: %v, want it given up (identity.ErrNoRecipient)", err)
	}
}

// The first admin's invitation goes to the address alone, in English,
// with the host, the link and its end.
func TestTheFirstAdminsLinkGoesToItsAddress(t *testing.T) {
	o := deliverytest.NewOutside()
	until := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	err := accountmail.FirstAdmin(t.Context(), o.Mailer(), "chat.example", "ada@example.org", "https://chat.example/join#first", until)
	if err != nil {
		t.Fatal(err)
	}
	mailed := o.Mailed()
	if len(mailed) != 1 || mailed[0].To != "ada@example.org" || !strings.Contains(mailed[0].Text, "join#first") ||
		!strings.Contains(mailed[0].Text, "chat.example") || !strings.Contains(mailed[0].Text, "2026-12-09 10:00") ||
		mailed[0].Subject != "You are invited to Aiyori" {
		t.Errorf("mailed %+v, want the English invitation to Ada with the link and its end", mailed)
	}
}

// The worker sends a person's notices: a new key, passkey or sign-on link,
// and to an admin an address a sign-on took, to the account's address, a changed address to the one it replaced,
// also when the same change disabled the account. A failed send is the
// job's error; an account without an address is no recipient.
func TestTheWorkerSendsEachNotice(t *testing.T) {
	o := deliverytest.NewOutside()
	bob, dana, gone := uuid.New(), uuid.New(), uuid.New()
	o.Contacts[bob] = delivery.Contact{Email: "bob@example.org", Language: "es"}
	o.Languages[dana] = "de" // disabled by the change that replaced her address
	orphan := notice(gone, identity.NoticePasskeyAdded, "Laptop", "")
	s, p := newService(o,
		notice(bob, identity.NoticeAPIKeyCreated, "CI", ""), notice(bob, identity.NoticePasskeyAdded, "Laptop", ""),
		notice(bob, identity.NoticeSignOnLinked, "Okta", ""), notice(dana, identity.NoticeAddressChanged, "", "dana@example.org"),
		notice(bob, identity.NoticeSignOnRefused, "Okta", "carol@example.org"), orphan)
	for _, id := range []uuid.UUID{bob, dana} {
		if err := s.SendNotices(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	mailed := o.Mailed()
	want := []struct{ to, text, subject string }{
		{"bob@example.org", `"CI"`, "clave de API"}, {"bob@example.org", `"Laptop"`, "llave de acceso"},
		{"bob@example.org", `"Okta"`, "inicio de sesión"}, {"bob@example.org", "carol@example.org", "Se ha rechazado un inicio de sesión"},
		{"dana@example.org", "chat.example", "Adresse Ihres Kontos bei Aiyori"},
	}
	if len(mailed) != len(want) {
		t.Fatalf("mailed %+v", mailed)
	}
	for i, w := range want {
		if m := mailed[i]; m.To != w.to || !strings.Contains(m.Text, w.text) || !strings.Contains(m.Subject, w.subject) {
			t.Errorf("mail %d: %+v, want %+v", i, m, w)
		}
	}
	if err := s.SendNotices(t.Context(), gone); err == nil || !errors.Is(p.answered[orphan.ID], identity.ErrNoRecipient) {
		t.Errorf("a notice without an address: %v, %v", err, p.answered[orphan.ID])
	}
	o.MailFails = true
	if err := s.SendNotices(t.Context(), bob); err == nil {
		t.Error("a failed send reported no error, so the job would not run again")
	}
}

// Every mail has its text in each language.
func TestEveryMailSpeaksEachLanguage(t *testing.T) {
	for _, lang := range []string{"en", "de", "es"} {
		o := deliverytest.NewOutside()
		id := uuid.New()
		o.Contacts[id] = delivery.Contact{Email: "x@example.org", Language: lang}
		o.Languages[id] = lang
		s, _ := newService(o, notice(id, identity.NoticeAPIKeyCreated, "CI", ""), notice(id, identity.NoticePasskeyAdded, "Laptop", ""),
			notice(id, identity.NoticeSignOnLinked, "Okta", ""), notice(id, identity.NoticeAddressChanged, "", "old@example.org"),
			notice(id, identity.NoticeSignOnRefused, "Okta", "carol@example.org"))
		if err := s.SendNotices(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if err := s.Invitation(t.Context(), id, "y@example.org", "https://chat.example/join#x", time.Now()); err != nil {
			t.Fatal(err)
		}
		for _, m := range o.Mailed() {
			if m.Subject == "" || m.Text == "" || strings.Contains(m.Text, "%!") {
				t.Errorf("%s: %+v", lang, m)
			}
		}
	}
}
