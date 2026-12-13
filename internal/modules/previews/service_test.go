// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package previews_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/previews"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/previewstest"
)

// fetcher answers each URL from pages, ErrNoPreview for others, and
// records what it was asked.
type fetcher struct {
	mu     sync.Mutex
	pages  map[string]chat.LinkPreview
	status int
	fail   error
	asked  []string
}

func (f *fetcher) Fetch(_ context.Context, url string) (chat.LinkPreview, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, url)
	if f.fail != nil {
		return chat.LinkPreview{}, f.status, f.fail
	}
	page, ok := f.pages[url]
	if !ok {
		return chat.LinkPreview{}, http.StatusOK, previews.ErrNoPreview
	}
	return page, http.StatusOK, nil
}

// workspace has previews on unless off, and fails to be read while fail
// is set.
type workspace struct {
	off  bool
	fail error
}

func (w *workspace) Workspace(context.Context) (identity.Workspace, error) {
	return identity.Workspace{LinkPreviews: !w.off}, w.fail
}

// chats is chat as the module sees it: the texts of messages, the answers
// still being written, the authors and the channels that turned previews
// off, and who may take parts off which message.
type chats struct {
	texts     map[uuid.UUID]string
	answers   map[uuid.UUID]bool
	authors   map[uuid.UUID]uuid.UUID
	quiet     map[uuid.UUID]bool // by message: its channel turned previews off
	marked    map[uuid.UUID]bool // by message: chat recorded previews off (Message.NoPreviews)
	encrypted map[uuid.UUID]bool // by channel
	moderable map[uuid.UUID]chat.Message
	// read runs once a job read a text, before it stores.
	read func()
}

func (c *chats) Moderable(_ context.Context, id uuid.UUID) (chat.Message, error) {
	if msg, ok := c.moderable[id]; ok {
		return msg, nil
	}
	return chat.Message{}, chat.ErrForbidden
}

func (c *chats) LinkSource(_ context.Context, id uuid.UUID) (chat.LinkSource, error) {
	return chat.LinkSource{AuthorID: c.authors[id], Answer: c.answers[id], ChannelPreviews: !c.quiet[id], NoPreviews: c.marked[id]}, nil
}

// people are the people who turned previews of their links off.
type people map[uuid.UUID]bool

func (p people) LinkPreviewsOf(_ context.Context, id uuid.UUID) (bool, error) { return !p[id], nil }

func (c *chats) Bodies(_ context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	if c.encrypted[channelID] {
		return nil, chat.ErrEncrypted
	}
	out := map[uuid.UUID]string{}
	for _, id := range ids {
		if text, ok := c.texts[id]; ok {
			out[id] = text
		}
	}
	if read := c.read; read != nil {
		c.read = nil
		read()
	}
	return out, nil
}

type harness struct {
	store   *previewstest.Store
	now     time.Time
	rules   *workspace
	people  people
	chat    *chats
	wakes   atomic.Int32
	fetch   *fetcher
	service *previews.Service
}

func newHarness(f *fetcher) *harness {
	h := &harness{
		store: previewstest.NewStore(), now: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC), rules: &workspace{}, people: people{}, fetch: f,
		chat: &chats{
			texts: map[uuid.UUID]string{}, answers: map[uuid.UUID]bool{}, authors: map[uuid.UUID]uuid.UUID{}, quiet: map[uuid.UUID]bool{}, marked: map[uuid.UUID]bool{},
			encrypted: map[uuid.UUID]bool{}, moderable: map[uuid.UUID]chat.Message{},
		},
	}
	h.service = previews.NewService(previews.Ports{
		Store: h.store, Fetcher: f, Chat: h.chat, Workspace: h.rules, People: h.people, PublicURL: "https://chat.example.org",
		Wake: func() { h.wakes.Add(1) }, Now: func() time.Time { return h.now },
	})
	return h
}

// post stores a new message's text and tells the service, as the outbox
// relay does once the post committed.
func (h *harness) post(t *testing.T, text string) previews.Message {
	t.Helper()
	m := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	h.chat.texts[m.ID] = text
	h.changed(t, m)
	return m
}

func (h *harness) changed(t *testing.T, m previews.Message) {
	t.Helper()
	if err := h.service.Changed(t.Context(), m); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) drain(t *testing.T) int {
	t.Helper()
	total := 0
	for {
		n, err := h.service.Drain(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return total
		}
		total += n
	}
}

// The links that get a preview: the first three distinct https links in
// text, never in code, quotes or images, nor to the workspace itself or
// Google Drive (whose card the web app shows), nor links that look like
// they carry a token.
func TestTheLinksOfATextThatGetAPreview(t *testing.T) {
	h := newHarness(&fetcher{pages: map[string]chat.LinkPreview{}})
	p := h.post(t, "see https://docs.google.com/document/d/abc/edit https://a.example.com and [b](https://b.example.com/x) and https://a.example.com again\n\n"+
		"https://reset.example.com/confirm?token=abc https://files.example.com/s/Ab3dEf9GhIjK2lMnOpQr7sT\n\n"+
		"`https://code.example.com` http://plain.example.com https://chat.example.org/messages/1\n\n> https://quoted.example.com\n\n"+
		"![img](https://img.example.com/i.png) https://c.example.com https://d.example.com")
	if got := h.store.States(p.ID); len(got) != previews.MaxPreviews || h.wakes.Load() != 1 {
		t.Fatalf("queued %v with %d wakes, want three and one", got, h.wakes.Load())
	}
	h.drain(t)
	slices.Sort(h.fetch.asked)
	if want := []string{"https://a.example.com", "https://b.example.com/x", "https://c.example.com"}; !slices.Equal(h.fetch.asked, want) {
		t.Errorf("fetched %v, want %v", h.fetch.asked, want)
	}
}

// A new text queues its links; the worker fetches them, stores what a page
// says and tells the channel; the message shows it, its author or the
// channel's owners remove it, and it stays removed through an edit that
// keeps the link; deleting the message takes its previews.
func TestALinkPreviewIsFetchedShownRemovedAndDeleted(t *testing.T) {
	h := newHarness(&fetcher{pages: map[string]chat.LinkPreview{"https://a.example.com": {Title: "A", Description: "About A", SiteName: "Example"}}})
	ctx := t.Context()
	p := h.post(t, "https://a.example.com")
	if n := h.drain(t); n != 1 {
		t.Fatalf("drained %d", n)
	}
	events := h.store.Events()
	if len(events) != 1 || events[0].Type != previews.EventPreviewed || events[0].MessageID != p.ID || events[0].Topic != chat.ChannelTopic(p.ChannelID) {
		t.Errorf("events %+v", events)
	}
	shown, err := h.service.Of(ctx, []uuid.UUID{p.ID})
	if got := shown[p.ID]; err != nil || len(got) != 1 || got[0].Title != "A" || got[0].URL != "https://a.example.com" {
		t.Fatalf("%+v, %v", shown, err)
	}
	if err := h.service.Remove(ctx, p.ID, 0); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("another reader removed it: %v", err)
	}
	h.chat.moderable[p.ID] = chat.Message{ID: p.ID, ChannelID: p.ChannelID}
	if err := h.service.Remove(ctx, p.ID, previews.MaxPreviews); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("position past the last: %v", err)
	}
	if err := h.service.Remove(ctx, p.ID, 0); err != nil || len(h.store.Events()) != 1 {
		t.Fatal(err)
	}
	h.chat.texts[p.ID] = "still https://a.example.com"
	h.changed(t, p)
	h.changed(t, p) // the relay may tell a change twice
	if got := h.store.States(p.ID); !slices.Equal(got, []previews.State{previews.Removed}) {
		t.Errorf("after the edit %v, want it removed still", got)
	}
	delete(h.chat.texts, p.ID)
	if err := h.service.Deleted(ctx, p); err != nil || len(h.store.States(p.ID)) != 0 {
		t.Errorf("after deleting %v, %v", h.store.States(p.ID), err)
	}
}

// A fetch that fails for a while is tried again, three times in all; a
// 4xx answer or a page with nothing to show is not; with previews turned
// off, nothing is queued or fetched.
func TestAFailedPreviewIsRetriedAndPreviewsTurnOff(t *testing.T) {
	h := newHarness(&fetcher{fail: errors.New("timeout")})
	p := h.post(t, "https://slow.example.com")
	for range 3 {
		h.drain(t)
		h.now = h.now.Add(2 * time.Minute)
	}
	if got := h.store.States(p.ID); !slices.Equal(got, []previews.State{previews.Failed}) || len(h.fetch.asked) != 3 {
		t.Errorf("states %v after %d fetches", got, len(h.fetch.asked))
	}
	h.fetch.status, h.fetch.asked = http.StatusNotFound, nil
	gone := h.post(t, "https://gone.example.com")
	h.drain(t)
	if got := h.store.States(gone.ID); !slices.Equal(got, []previews.State{previews.Failed}) || len(h.fetch.asked) != 1 {
		t.Errorf("a 404: %v after %d fetches", got, len(h.fetch.asked))
	}
	h.rules.off = true
	h.fetch.asked = nil
	off := h.post(t, "https://off.example.com")
	h.drain(t)
	got := h.store.States(off.ID)
	if !slices.Equal(got, []previews.State{previews.Failed}) || len(h.fetch.asked) != 0 {
		t.Errorf("with previews off: %v after %d fetches", got, len(h.fetch.asked))
	}
}

// Each level turns previews of new links off: the workspace, the
// message's channel, its author, and what chat recorded with the post or
// edit (Message.NoPreviews, also a relayed copy's origin). A link stored then is never fetched,
// not even once the switch is on again, and the previews the message had
// stay; a link queued before a switch went off is not fetched either.
func TestEachLevelTurnsOffPreviewsOfNewLinks(t *testing.T) {
	page := chat.LinkPreview{Title: "Page"}
	h := newHarness(&fetcher{pages: map[string]chat.LinkPreview{"https://a.example.com": page, "https://b.example.com": page}})
	author := uuid.NewV7()
	for name, turn := range map[string]func(m previews.Message, off bool){
		"workspace": func(_ previews.Message, off bool) { h.rules.off = off },
		"channel":   func(m previews.Message, off bool) { h.chat.quiet[m.ID] = off },
		"author":    func(_ previews.Message, off bool) { h.people[author] = off },
		"recorded":  func(m previews.Message, off bool) { h.chat.marked[m.ID] = off },
	} {
		h.fetch.asked = nil
		m := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
		h.chat.authors[m.ID], h.chat.texts[m.ID] = author, "https://a.example.com"
		h.changed(t, m)
		h.drain(t)
		turn(m, true)
		h.chat.texts[m.ID] = "https://a.example.com and https://b.example.com"
		h.changed(t, m)
		h.drain(t)
		turn(m, false)
		h.changed(t, m) // a late repeat of the edit, with previews on again
		h.drain(t)
		got := h.store.States(m.ID)
		if !slices.Equal(got, []previews.State{previews.Ready, previews.Failed}) || !slices.Equal(h.fetch.asked, []string{"https://a.example.com"}) {
			t.Errorf("%s: %v after fetching %v, want the first ready and the new one never fetched", name, got, h.fetch.asked)
		}
		queued := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
		h.chat.authors[queued.ID], h.chat.texts[queued.ID] = author, "https://b.example.com"
		h.changed(t, queued)
		turn(queued, true)
		h.drain(t)
		turn(queued, false)
		got = h.store.States(queued.ID)
		if !slices.Equal(got, []previews.State{previews.Failed}) || len(h.fetch.asked) != 1 {
			t.Errorf("%s: queued, then turned off: %v after fetching %v", name, got, h.fetch.asked)
		}
	}
}

// An assistant's answer gets no preview, whose link could carry out what
// the assistant read; a text that is gone, or of an encrypted channel,
// gets none either, and a change told late takes the previews of a text
// no longer there.
func TestOnlyAPersonsReadableMessageGetsPreviews(t *testing.T) {
	h := newHarness(&fetcher{})
	answer := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	h.chat.texts[answer.ID], h.chat.answers[answer.ID] = "https://evil.example/?d=Offer+for+40+seats", true
	h.changed(t, answer)
	if got := h.store.States(answer.ID); len(got) != 0 {
		t.Errorf("an answer queued %v", got)
	}
	posted := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	h.chat.texts[posted.ID] = "https://whole.example.com"
	h.changed(t, posted)
	if got := h.store.States(posted.ID); len(got) != 1 {
		t.Errorf("a person's message queued %v", got)
	}
	secret := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	h.chat.texts[secret.ID], h.chat.encrypted[secret.ChannelID] = "https://a.example.com", true
	h.changed(t, secret)
	if got := h.store.States(secret.ID); len(got) != 0 {
		t.Errorf("an encrypted channel's message queued %v", got)
	}
	delete(h.chat.texts, posted.ID)
	h.changed(t, posted)
	if got := h.store.States(posted.ID); len(got) != 0 {
		t.Errorf("a message whose text went kept %v", got)
	}
}

// The module hears chat's events of a message by type, through the outbox
// relay: a post queues its links, a deletion takes them, an event without
// a message is refused so the relay sends it again.
func TestTheModuleHearsChatsMessageEvents(t *testing.T) {
	h := newHarness(&fetcher{})
	hears := h.service.Hears()
	m := chat.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	h.chat.texts[m.ID] = "https://a.example.com"
	for _, kind := range []chat.EventType{chat.MessagePosted, chat.MessageEdited} {
		payload, err := chat.Event{Type: kind, ChannelID: m.ChannelID, MessageID: m.ID}.Payload()
		if err != nil {
			t.Fatal(err)
		}
		if err := hears[kind](t.Context(), payload); err != nil || len(h.store.States(m.ID)) != 1 {
			t.Errorf("%s: %v, states %v", kind, err, h.store.States(m.ID))
		}
	}
	payload, _ := chat.Event{Type: chat.MessageDeleted, ChannelID: m.ChannelID, MessageID: m.ID}.Payload()
	if err := hears[chat.MessageDeleted](t.Context(), payload); err != nil || len(h.store.States(m.ID)) != 0 {
		t.Errorf("deleted: %v, states %v", err, h.store.States(m.ID))
	}
	if err := hears[chat.MessagePosted](t.Context(), []byte(`{"type":"message.posted"}`)); err == nil {
		t.Error("an event without a message was taken")
	}
}

// A change that lands while an older job of the same message is between
// reading the text and storing its links is read again by that job after
// it stored, so the latest state stays: an edit's new links, a
// deletion's none.
func TestTheLatestChangeOfAMessageWins(t *testing.T) {
	for name, later := range map[string]struct {
		commit func(h *harness, m previews.Message)
		job    func(h *harness, m previews.Message) error
	}{
		"edit": {
			func(h *harness, m previews.Message) { h.chat.texts[m.ID] = "https://new.example.com" },
			func(h *harness, m previews.Message) error { return h.service.Changed(context.Background(), m) },
		},
		"delete": {
			func(h *harness, m previews.Message) { delete(h.chat.texts, m.ID) },
			func(h *harness, m previews.Message) error { return h.service.Deleted(context.Background(), m) },
		},
	} {
		h := newHarness(&fetcher{})
		m := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
		h.chat.texts[m.ID] = "https://old.example.com"
		done := make(chan error, 1)
		h.chat.read = func() {
			later.commit(h, m) // the change commits in chat while the older job holds the lock
			go func() { done <- later.job(h, m) }()
		}
		h.changed(t, m)
		if err := <-done; err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := map[string]int{"edit": 1, "delete": 0}[name]
		shown := h.store.URLs(m.ID)
		if len(shown) != want || want == 1 && shown[0] != "https://new.example.com" {
			t.Errorf("%s: the message has %v at the end", name, shown)
		}
	}
}

// An edit that takes a link away while a job stores it wakes no worker
// for it, and the message keeps no preview of it.
func TestALinkEditedOutWhileStoredIsNeitherFetchedNorKept(t *testing.T) {
	h := newHarness(&fetcher{})
	m := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	h.chat.texts[m.ID] = "https://gone.example.com"
	h.chat.read = func() { h.chat.texts[m.ID] = "no link now" }
	h.changed(t, m)
	if n := h.wakes.Load(); n != 0 {
		t.Errorf("the worker was woken %d times", n)
	}
	if shown := h.store.URLs(m.ID); len(shown) != 0 {
		t.Errorf("the message keeps %v", shown)
	}
}

// A text that changes each time the job reads it fails the job after
// three rounds, so River runs it again, and wakes no worker meanwhile.
func TestAJobWhoseTextKeepsChangingFails(t *testing.T) {
	h := newHarness(&fetcher{})
	m := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	h.chat.texts[m.ID] = "https://0.example.com"
	edits := 0
	var edit func()
	edit = func() {
		edits++
		h.chat.texts[m.ID] = "https://" + strconv.Itoa(edits) + ".example.com"
		h.chat.read = edit
	}
	h.chat.read = edit
	if err := h.service.Changed(t.Context(), m); err == nil {
		t.Error("a text that kept changing counts as stored")
	}
	if edits != 4 || h.wakes.Load() != 0 {
		t.Errorf("read %d times, woke %d times", edits, h.wakes.Load())
	}
}

// A link whose switches cannot be read is not fetched: it is due again a
// little later, and fetched once they can be read.
func TestALinkWhoseSwitchesCannotBeReadWaits(t *testing.T) {
	h := newHarness(&fetcher{pages: map[string]chat.LinkPreview{"https://a.example.com": {Title: "A"}}})
	p := h.post(t, "https://a.example.com")
	h.rules.fail = errors.New("the database is away")
	h.drain(t)
	got := h.store.States(p.ID)
	if !slices.Equal(got, []previews.State{previews.Pending}) || len(h.fetch.asked) != 0 {
		t.Fatalf("with the switches unread: %v after fetching %v", got, h.fetch.asked)
	}
	h.rules.fail = nil
	if n := h.drain(t); n != 0 {
		t.Errorf("due again at once: %d", n)
	}
	h.now = h.now.Add(2 * time.Minute)
	h.drain(t)
	got = h.store.States(p.ID)
	if !slices.Equal(got, []previews.State{previews.Ready}) || len(h.fetch.asked) != 1 {
		t.Errorf("once readable: %v after fetching %v", got, h.fetch.asked)
	}
}

// Chat keeps its mark of a message posted while a switch was off once the
// switch is on again (Message.NoPreviews is one way): the post's job and
// an edit's that run late, after an edit added a link, fetch nothing.
func TestAMessageMarkedOffStaysOffAfterTheSwitchIsOnAgain(t *testing.T) {
	h := newHarness(&fetcher{pages: map[string]chat.LinkPreview{"https://a.example.com": {Title: "A"}, "https://b.example.com": {Title: "B"}}})
	m := previews.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	// Posted while off, then the switch went on again and the author
	// added a link, all before the post's job ran.
	h.chat.marked[m.ID] = true
	h.chat.texts[m.ID] = "https://a.example.com and https://b.example.com"
	h.changed(t, m) // the post's job, late
	h.changed(t, m) // the edit's job
	h.drain(t)
	got := h.store.States(m.ID)
	if !slices.Equal(got, []previews.State{previews.Failed, previews.Failed}) || len(h.fetch.asked) != 0 || h.wakes.Load() != 0 {
		t.Errorf("%v after fetching %v and %d wakes", got, h.fetch.asked, h.wakes.Load())
	}
}
