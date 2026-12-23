// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest_test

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
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/digest"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// digestPerson turns the digest on at hour and confirms the address with
// the link of the mail.
func (h *harness) digestPerson(o *deliverytest.Outside, language string, hour int) (context.Context, uuid.UUID) {
	h.t.Helper()
	ctx, id := h.Person()
	o.Contacts[id] = delivery.Contact{Email: "person@example.org", Language: language, Role: identity.RoleMember}
	if err := h.service.SetDigest(ctx, hour, 0); err != nil {
		h.t.Fatal(err)
	}
	if len(o.Mailed()) != 0 {
		h.t.Fatal("the request mailed the link itself")
	}
	if err := h.sendConfirmations(o); err != nil {
		h.t.Fatal(err)
	}
	mails := o.Mailed()
	if len(mails) != 1 || mails[0].To != "person@example.org" {
		h.t.Fatalf("confirmation: %+v", mails)
	}
	err := h.service.ConfirmDigest(ctx, token(h.t, mails[0].Text))
	if v := h.View(ctx); err != nil || !v.DigestConfirmed || v.DigestHour != hour {
		h.t.Fatalf("confirm: %+v, %v", v, err)
	}
	return ctx, id
}

func token(t *testing.T, text string) string {
	t.Helper()
	_, after, ok := strings.Cut(text, "https://chat.example.org/settings/notifications#digest=")
	if !ok {
		t.Fatalf("no link in %q", text)
	}
	return strings.Fields(after)[0]
}

func (h *harness) sendDigests() int {
	h.t.Helper()
	n, err := h.service.SendDigests(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return n
}

func TestTheDigestArrivesAtTheHourWithTheUnreadItemsAndNoText(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, me := h.digestPerson(o, "es", 10) // UTC; it is 09:00
	h.Update(ctx, preferences.SettingsChange{Level: notify.LevelMentions, Keywords: []string{}, TimeZone: "UTC"})
	_, ben := h.Person()
	general, dm := h.Channel(me, ben), h.Channel(me, ben)
	o.Names[general], o.Names[dm] = "#general", "Ben Berger"
	h.Conversations.Pending = []notify.Conversation{{ChannelID: general, Unread: 3}, {ChannelID: dm, Direct: true, Unread: 1}}
	r := h.Message(general, ben, notify.Recipient{UserID: me, Source: notify.SourceMention})
	h.Conversations.Texts[r.MessageID] = "the secret plan"
	h.Deliver(r)

	if h.sendDigests() != 0 {
		t.Fatal("sent before its hour")
	}
	h.Now = h.Now.Add(time.Hour)
	if h.sendDigests() != 1 || h.sendDigests() != 0 {
		t.Fatal("not sent once at its hour")
	}
	mail := o.Mailed()[0]
	for _, want := range []string{
		"#general: 3 sin leer", "Ben Berger: 1 sin leer", "https://chat.example.org/channels/" + general.String(),
		"Menciones y palabras clave: 1", "10:00 (UTC)",
	} {
		if !strings.Contains(mail.Text, want) {
			t.Errorf("digest lacks %q:\n%s", want, mail.Text)
		}
	}
	if mail.Subject != "Sus elementos sin leer en Aiyori" || strings.Contains(mail.Text, "secret") {
		t.Errorf("digest %q:\n%s", mail.Subject, mail.Text)
	}
	h.Now = h.Now.Add(24 * time.Hour)
	if h.sendDigests() != 1 {
		t.Error("not sent the next day")
	}
}

func TestTheDigestWaitsForDoNotDisturbAndSkipsAnEmptyInbox(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, me := h.digestPerson(o, "en", 9)
	if _, err := h.Parts.Preferences.SetDND(ctx, h.Now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.Conversations.Pending = []notify.Conversation{{ChannelID: h.Channel(me), Unread: 1}}
	if h.sendDigests() != 0 {
		t.Fatal("sent during do not disturb")
	}
	h.Now = h.Now.Add(3 * time.Hour)
	if h.sendDigests() != 1 {
		t.Fatal("not sent once do not disturb ended")
	}
	o.Mailed()
	h.Conversations.Pending = nil
	h.Now = h.Now.Add(24 * time.Hour)
	if h.sendDigests() != 0 || len(o.Mailed()) != 0 {
		t.Error("an empty digest went")
	}
}

func TestTheDigestGoesOnlyToTheConfirmedAddress(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, me := h.digestPerson(o, "en", 9)
	h.Conversations.Pending = []notify.Conversation{{ChannelID: h.Channel(me), Unread: 1}}
	o.Contacts[me] = delivery.Contact{Email: "new@example.org", Language: "en"}
	if h.sendDigests() != 0 || len(o.Mailed()) != 0 {
		t.Fatal("sent to an address not confirmed")
	}
	if v := h.View(ctx); v.DigestConfirmed {
		t.Errorf("still confirmed after the address changed: %+v", v)
	}
	if err := h.service.SetDigest(ctx, 9, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.sendConfirmations(o); err != nil {
		t.Fatal(err)
	}
	mails := o.Mailed()
	if len(mails) != 1 || mails[0].To != "new@example.org" {
		t.Fatalf("confirmation: %+v", mails)
	}
	if err := h.service.SetDigest(ctx, 8, 0); err != nil || len(o.Confirming()) != 0 {
		t.Errorf("a second link within ten minutes: %v", err)
	}
	if err := h.service.ConfirmDigest(ctx, "wrong"); !errors.Is(err, delivery.ErrInvalidInput) {
		t.Errorf("a wrong token: %v", err)
	}
	h.Now = h.Now.Add(25 * time.Hour)
	if err := h.service.ConfirmDigest(ctx, token(t, mails[0].Text)); !errors.Is(err, delivery.ErrInvalidInput) {
		t.Errorf("an expired token: %v", err)
	}
}

func TestTheDigestIsTurnedOffAndNeedsMail(t *testing.T) {
	h := newHarness(t)
	ctx, _ := h.Person()
	if err := h.service.SetDigest(ctx, 9, 0); !errors.Is(err, delivery.ErrConflict) {
		t.Errorf("turned on without mail: %v", err)
	}
	o := h.Outside()
	ctx, me := h.digestPerson(o, "de", 9)
	if !strings.Contains(o.Contacts[me].Email, "@") {
		t.Fatal("no address")
	}
	err := h.service.EndDigest(ctx)
	if v := h.View(ctx); err != nil || v.DigestHour != -1 {
		t.Fatalf("off: %+v, %v", v, err)
	}
	h.Conversations.Pending = []notify.Conversation{{ChannelID: h.Channel(me), Unread: 1}}
	if h.sendDigests() != 0 {
		t.Error("sent while off")
	}
	if err := h.service.SetDigest(ctx, 24, 0); !errors.Is(err, delivery.ErrInvalidInput) {
		t.Errorf("hour 24: %v", err)
	}
	none, _ := h.Person()
	o.Contacts[identityOf(t, none)] = delivery.Contact{Language: "en"}
	if err := h.service.SetDigest(none, 9, 0); !errors.Is(err, delivery.ErrConflict) {
		t.Errorf("an account without address: %v", err)
	}
}

func identityOf(t *testing.T, ctx context.Context) uuid.UUID {
	t.Helper()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return p.UserID
}

func TestEveryTextIsInEveryLanguage(t *testing.T) { deliverytest.CheckTexts(t, digest.Texts) }

// The request only queues the link: a mail server that fails makes the
// job fail, so River tries it again, and the next attempt mails a link
// that works. A queue that refuses the job lets the link be asked for
// again at once.
func TestAFailedConfirmationMailIsTriedAgain(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, me := h.Person()
	o.Contacts[me] = delivery.Contact{Email: "person@example.org", Language: "en", Role: identity.RoleMember}
	o.QueueFails = true
	if err := h.service.SetDigest(ctx, 9, 0); err == nil {
		t.Fatal("a refused job went unnoticed")
	}
	o.QueueFails = false
	o.MailFails = true
	if err := h.service.SetDigest(ctx, 9, 0); err != nil {
		t.Fatalf("the request waited for the mail server: %v", err)
	}
	queued := o.Confirming()
	if len(queued) != 1 || h.service.SendConfirmation(t.Context(), queued[0]) == nil {
		t.Fatalf("a failed send did not fail the job: %v", queued)
	}
	o.MailFails = false
	if err := h.service.SendConfirmation(t.Context(), queued[0]); err != nil {
		t.Fatal(err)
	}
	mails := o.Mailed()
	if len(mails) != 1 {
		t.Fatalf("no new link after the failure: %+v", mails)
	}
	if err := h.service.ConfirmDigest(ctx, token(t, mails[0].Text)); err != nil || !h.View(ctx).DigestConfirmed {
		t.Errorf("confirm: %+v, %v", h.View(ctx), err)
	}
}

// A mention left unread for the whole interval is mailed once, to the
// confirmed address and without its text; the daily digest can be off.
func TestAMentionLeftUnreadIsMailedAfterTheInterval(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, me := h.digestPerson(o, "en", 9)
	if err := h.service.SetDigest(ctx, -1, 15*time.Minute); err != nil || len(o.Mailed()) != 0 {
		t.Fatalf("missed mail on: %v", err)
	}
	if v := h.View(ctx); v.DigestHour != -1 || v.MissedEvery != 15*time.Minute {
		t.Fatalf("view %+v", v)
	}
	_, ben := h.Person()
	general := h.Channel(me, ben)
	r := h.Message(general, ben, notify.Recipient{UserID: me, Source: notify.SourceMention})
	h.Conversations.Texts[r.MessageID] = "the secret plan"
	h.Deliver(r)
	if h.sendDigests() != 0 {
		t.Fatal("mailed before the mention was unread for 15 minutes")
	}
	h.Now = h.Now.Add(15 * time.Minute)
	if h.sendDigests() != 1 || h.sendDigests() != 0 {
		t.Fatal("not mailed once")
	}
	mail := o.Mailed()[0]
	if mail.Subject != "You have unread mentions and direct messages in Aiyori" || !strings.Contains(mail.Text, "Mentions and keywords: 1") ||
		!strings.Contains(mail.Text, "15 minutes") || strings.Contains(mail.Text, "secret") {
		t.Errorf("mail %q:\n%s", mail.Subject, mail.Text)
	}
	if err := h.service.SetDigest(ctx, -1, 10*time.Minute); !errors.Is(err, delivery.ErrInvalidInput) {
		t.Errorf("another interval: %v", err)
	}
	if err := h.service.SetDigest(ctx, -1, 0); !errors.Is(err, delivery.ErrInvalidInput) {
		t.Errorf("neither: %v", err)
	}
}

// The confirmation goes with no transaction open, so a slow mail server
// holds no row; an attempt after one that failed mails a new link, and
// the link of the failed one no longer works.
func TestTheConfirmationGoesOutsideATransaction(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, id := h.Person()
	o.Contacts[id] = delivery.Contact{Email: "person@example.org", Language: "en", Role: identity.RoleMember}
	if err := h.service.SetDigest(ctx, 9, 0); err != nil {
		t.Fatal(err)
	}
	var open []bool
	var failed string
	o.Mailing = func(m delivery.Mail) error {
		open = append(open, h.Choices.Open())
		if len(open) == 1 {
			failed = token(t, m.Text)
		}
		return nil
	}
	o.MailFails = true
	err := h.service.SendConfirmation(t.Context(), id)
	if err == nil {
		t.Fatal("a failed mail did not fail the job")
	}
	o.MailFails = false
	err = h.service.SendConfirmation(t.Context(), id)
	if err != nil || len(open) != 2 || open[0] || open[1] {
		t.Fatalf("attempts %v, a transaction open while mailing: %v", err, open)
	}
	if err := h.service.ConfirmDigest(ctx, failed); !errors.Is(err, delivery.ErrInvalidInput) {
		t.Errorf("the failed attempt's link works: %v", err)
	}
	mails := o.Mailed()
	if len(mails) != 1 {
		t.Fatalf("mails %+v", mails)
	}
	if err := h.service.ConfirmDigest(ctx, token(t, mails[0].Text)); err != nil {
		t.Errorf("the new link: %v", err)
	}
}

// refuse makes the mail server refuse every address for good and counts
// the attempts.
func refuse(o *deliverytest.Outside) *int {
	n := 0
	o.Mailing = func(delivery.Mail) error {
		n++
		return fmt.Errorf("%w: 550 5.1.1 no such user", delivery.ErrRefused)
	}
	return &n
}

// An address the mail server refuses is tried once a day, by the digest
// and the missed mail together, and the person and the log say why no
// mail comes; the next day it is tried again, and once it takes mail the
// refusal is over.
func TestARefusedAddressIsTriedOnceADay(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	p := h.missedPerson(o)
	if err := h.service.SetDigest(p.ctx, 9, 15*time.Minute); err != nil {
		t.Fatal(err)
	}
	h.Conversations.Pending = []notify.Conversation{{ChannelID: p.gen, Unread: 1}}
	h.mention(p)
	attempts := refuse(o)
	for range 5 {
		if h.sendDigests() != 0 {
			t.Fatal("a refused mail counts as sent")
		}
		h.Now = h.Now.Add(15 * time.Minute)
		h.mention(p)
	}
	if *attempts != 1 || !h.View(p.ctx).MailRefusedAt.Equal(h.Now.Add(-75*time.Minute)) || !h.View(p.ctx).DigestConfirmed {
		t.Fatalf("%d attempts, view %+v", *attempts, h.View(p.ctx))
	}
	if !strings.Contains(h.Logs.String(), p.me.String()) || !strings.Contains(h.Logs.String(), "550 5.1.1") || strings.Contains(h.Logs.String(), "person@") {
		t.Errorf("the log: %s", h.Logs)
	}
	h.Now = h.Now.Add(24 * time.Hour)
	h.sendDigests()
	if *attempts != 2 {
		t.Fatalf("%d attempts the next day", *attempts)
	}
	o.Mailing = nil
	h.Now = h.Now.Add(24 * time.Hour)
	if h.sendDigests() == 0 || !h.View(p.ctx).MailRefusedAt.IsZero() {
		t.Errorf("after a mail went: %+v", h.View(p.ctx))
	}
}

// A confirmation link to a refused address ends its job; the person sees
// it, and gets no new link that day unless their address changes.
func TestARefusedConfirmationIsNotTriedAgain(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, me := h.Person()
	o.Contacts[me] = delivery.Contact{Email: "gone@example.org", Language: "en", Role: identity.RoleMember}
	attempts := refuse(o)
	if err := h.service.SetDigest(ctx, 9, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.sendConfirmations(o); err != nil {
		t.Fatalf("the job runs again: %v", err)
	}
	h.Now = h.Now.Add(time.Hour)
	if err := h.service.SetDigest(ctx, 10, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.sendConfirmations(o); err != nil || *attempts != 1 || h.View(ctx).MailRefusedAt.IsZero() {
		t.Fatalf("%d attempts, view %+v: %v", *attempts, h.View(ctx), err)
	}
	o.Mailing = nil
	o.Contacts[me] = delivery.Contact{Email: "here@example.org", Language: "en", Role: identity.RoleMember}
	if !h.View(ctx).MailRefusedAt.IsZero() {
		t.Error("the new address counts as refused")
	}
	if err := h.service.SetDigest(ctx, 11, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.sendConfirmations(o); err != nil || len(o.Mailed()) != 1 {
		t.Errorf("no link to the new address: %v", err)
	}
}
