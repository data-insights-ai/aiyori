// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// copiedFlow is an incoming webhook's copy with a step after its post.
const copiedFlow = `{"trigger":{"kind":"webhook"},"steps":[
  {"id":"p","kind":"post","message":"webhook","thread":"none"},
  {"id":"q","kind":"post","text":"after","thread":"none"}]}`

// A copied webhook's old URL posts in the request, with its thread, files,
// display name and mentions as before; the run's next step goes on after.
func TestACopiedWebhookPostsInTheRequest(t *testing.T) {
	w := newWorld(t)
	wf := w.create(copiedFlow)
	root := w.chat.message(w.channel, w.member, "deploy?", identity.KindPerson)
	file := uuid.NewV7()
	var attachedAs uuid.UUID
	with := integrations.CopiedPost{
		ThreadRootID: root, Persona: &chat.Persona{Name: "CI", Emoji: "🤖"}, Mentions: true,
		Attach: func(as context.Context, place uuid.UUID) ([]uuid.UUID, error) {
			p, _ := identity.PrincipalFrom(as)
			attachedAs = p.UserID
			return []uuid.UUID{file}, nil
		},
	}
	got, err := w.runs.PostCopied(context.Background(), wf.ID, []byte(`{"text":"built for <@`+w.member.String()+`>"}`), with)
	if err != nil {
		t.Fatal(err)
	}
	posts := w.chat.posted()
	if len(posts) != 1 || posts[0].id != got.ID || posts[0].root != root || !strings.Contains(posts[0].text, "<@"+w.member.String()+">") ||
		!slices.Equal(posts[0].files, []uuid.UUID{file}) || posts[0].persona == nil || posts[0].persona.Name != "CI" ||
		attachedAs != posts[0].author {
		t.Fatalf("posts %+v, attached as %s; want the message in the request", posts, attachedAs)
	}
	queued := w.store.Enqueued()
	if len(queued) != 1 {
		t.Fatalf("enqueued %v; want the run once, by its first move", queued)
	}
	if err := w.runs.Advance(context.Background(), queued[0]); err != nil {
		t.Fatal(err)
	}
	if posts := w.chat.posted(); len(posts) != 2 || posts[1].text != "after" {
		t.Errorf("posts %+v; want the next step after the request", posts)
	}
}

// What the request names is refused before a run starts: a workflow that
// does not act, does not post the webhook's message first, or whose files
// cannot be fetched starts none.
func TestACopiedWebhookRefusesBeforeARun(t *testing.T) {
	w := newWorld(t)
	paused := w.create(copiedFlow)
	if err := w.setEnabled(paused.ID, false); err != nil {
		t.Fatal(err)
	}
	other := w.create(`{"trigger":{"kind":"webhook"},"steps":[{"id":"q","kind":"post","text":"hi","thread":"none"}]}`)
	unfetched := w.create(copiedFlow)
	fetchFailed := errors.New("files: could not be fetched")
	failing := integrations.CopiedPost{Attach: func(context.Context, uuid.UUID) ([]uuid.UUID, error) { return nil, fetchFailed }}
	for _, c := range []struct {
		id   uuid.UUID
		with integrations.CopiedPost
		want error
	}{
		{paused.ID, integrations.CopiedPost{}, integrations.ErrConflict},
		{other.ID, integrations.CopiedPost{}, integrations.ErrConflict},
		{unfetched.ID, failing, fetchFailed},
		{uuid.NewV7(), integrations.CopiedPost{}, integrations.ErrBadToken},
	} {
		_, err := w.runs.PostCopied(context.Background(), c.id, []byte(`{"text":"hi"}`), c.with)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v; want %v", c.id, err, c.want)
		}
	}
	if posts := w.chat.posted(); len(posts) != 0 {
		t.Errorf("posts %+v", posts)
	}
	for _, wf := range []uuid.UUID{paused.ID, other.ID, unfetched.ID} {
		if list, _, err := w.runs.List(w.as(w.owner), wf, uuid.UUID{}, 10); err != nil || len(list) != 0 {
			t.Errorf("runs of %s: %+v, %v", wf, list, err)
		}
	}
}

// A thread the request names wrongly is refused before a run starts, as an
// incoming webhook that is no copy refuses it, also where the owner may
// only reply: the message does not go to the top instead.
func TestACopiedWebhookRefusesAWrongThread(t *testing.T) {
	for name, wrong := range map[string]func(w *world) uuid.UUID{
		"an unknown id": func(*world) uuid.UUID { return uuid.NewV7() },
		"a reply": func(w *world) uuid.UUID {
			return w.reply(w.chat.message(w.channel, w.member, "deploy?", identity.KindPerson), "yes")
		},
		"another channel's message": func(w *world) uuid.UUID {
			return w.chat.message(w.other, w.member, "deploy?", identity.KindPerson)
		},
		"a deleted message": func(w *world) uuid.UUID {
			id := w.chat.message(w.channel, w.member, "deploy?", identity.KindPerson)
			w.chat.remove(id, true)
			return id
		},
	} {
		for _, repliesOnly := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, replies only %t", name, repliesOnly), func(t *testing.T) {
				w := newWorld(t)
				wf := w.create(copiedFlow)
				with := integrations.CopiedPost{ThreadRootID: wrong(w), Attach: func(context.Context, uuid.UUID) ([]uuid.UUID, error) {
					t.Error("fetched the files of a refused message")
					return nil, nil
				}}
				w.chat.repliesOnly = repliesOnly
				_, err := w.runs.PostCopied(context.Background(), wf.ID, []byte(`{"text":"built"}`), with)
				if !errors.Is(err, chat.ErrInvalidInput) || !strings.Contains(err.Error(), "threadRootId") {
					t.Errorf("%v; want an invalid threadRootId", err)
				}
				if posts, all := w.chat.posted(), w.webhookRuns(wf.ID); len(posts) != 0 || len(all) != 0 {
					t.Errorf("posts %+v, runs %+v; want none", posts, all)
				}
			})
		}
	}
}

// A thread that goes once the request was accepted does not lose its
// message: it goes to the top, and a retry gets it.
func TestACopiedWebhookOutlivesItsThread(t *testing.T) {
	w := newWorld(t)
	wf := w.create(copiedFlow)
	root := w.chat.message(w.channel, w.member, "deploy?", identity.KindPerson)
	with := integrations.CopiedPost{ThreadRootID: root, Once: &onceKey{name: "build-7"}, Attach: func(context.Context, uuid.UUID) ([]uuid.UUID, error) {
		w.chat.remove(root, true)
		return nil, nil
	}}
	first, err := w.runs.PostCopied(context.Background(), wf.ID, []byte(`{"text":"built"}`), with)
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.runs.PostCopied(context.Background(), wf.ID, []byte(`{"text":"built"}`), with)
	if err != nil || again.ID != first.ID {
		t.Errorf("again %s, %v; want %s", again.ID, err, first.ID)
	}
	if posts := w.chat.posted(); len(posts) != 1 || posts[0].id != first.ID || posts[0].root != (uuid.UUID{}) {
		t.Errorf("posts %+v; want the message once, at the top", posts)
	}
}

// onceKey is a request's Idempotency-Key: the message it posted.
type onceKey struct {
	name   string
	posted uuid.UUID
}

func (k *onceKey) Key() string { return k.name }

func (k *onceKey) Posted() uuid.UUID { return k.posted }

func (k *onceKey) Note(_ context.Context, id uuid.UUID) error { k.posted = id; return nil }

// A retry of a request whose answer was lost gets the message its first
// one had the workflow post, and starts no second run.
func TestACopiedWebhooksKeyPostsOnce(t *testing.T) {
	w := newWorld(t)
	wf := w.create(copiedFlow)
	key := &onceKey{name: "build-7"}
	with := integrations.CopiedPost{Once: key}
	first, err := w.runs.PostCopied(context.Background(), wf.ID, []byte(`{"text":"built"}`), with)
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.runs.PostCopied(context.Background(), wf.ID, []byte(`{"text":"built"}`), with)
	if err != nil || again.ID != first.ID || key.posted != first.ID {
		t.Errorf("again %s, %v; the key posted %s, want %s", again.ID, err, key.posted, first.ID)
	}
	if posts, queued := w.chat.posted(), w.store.Enqueued(); len(posts) != 1 || len(queued) != 1 {
		t.Errorf("posts %+v, runs %v; want one of each", posts, queued)
	}
}

// lostBeforeItsPost sends body with the key name and loses its server once
// the run is there and before its message is.
func (w *world) lostBeforeItsPost(wf uuid.UUID, name, body string) {
	w.t.Helper()
	defer func() {
		if recover() == nil {
			w.t.Fatal("the request was not lost")
		}
	}()
	w.chat.posting = func() { panic("the server is lost") }
	_, err := w.runs.PostCopied(context.Background(), wf, []byte(body), integrations.CopiedPost{Once: &onceKey{name: name}})
	w.t.Fatal(err)
}

// webhookRuns are the runs of a copied webhook's workflow.
func (w *world) webhookRuns(wf uuid.UUID) []runs.Detail {
	w.t.Helper()
	list, _, err := w.runs.List(w.as(w.owner), wf, uuid.UUID{}, 100)
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

// A retry goes on with the run of a request whose server was lost between
// the run and its post, also once the run's job posted without the key.
func TestACopiedWebhooksRetryGoesOnWithItsRun(t *testing.T) {
	for name, meanwhile := range map[string]func(*world, uuid.UUID){
		"nothing moved the run": func(*world, uuid.UUID) {},
		"its job posted": func(w *world, run uuid.UUID) {
			if err := w.runs.Advance(context.Background(), run); err != nil {
				w.t.Fatal(err)
			}
		},
		"its job ended it": func(w *world, run uuid.UUID) {
			if err := w.runs.Advance(context.Background(), run); err != nil {
				w.t.Fatal(err)
			}
			w.work()
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(copiedFlow)
			w.lostBeforeItsPost(wf.ID, "build-7", `{"text":"built"}`)
			meanwhile(w, w.webhookRuns(wf.ID)[0].ID)
			before := len(w.chat.posted())
			fetched := func(context.Context, uuid.UUID) ([]uuid.UUID, error) {
				t.Error("the retry fetched the files again")
				return nil, nil
			}
			got, err := w.runs.PostCopied(context.Background(), wf.ID, []byte(`{"text":"built"}`),
				integrations.CopiedPost{Once: &onceKey{name: "build-7"}, Attach: fetched})
			if err != nil {
				t.Fatal(err)
			}
			posts := w.chat.posted()
			if len(posts) != max(before, 1) || posts[0].id != got.ID || posts[0].text != "built" {
				t.Errorf("posts %+v after %d, answered %s; want the first request's message once", posts, before, got.ID)
			}
			if all := w.webhookRuns(wf.ID); len(all) != 1 {
				t.Errorf("runs %+v, want the first request's alone", all)
			}
		})
	}
}

// The key keeps to its body and its 24 hours, and a request over the
// hour's runs leaves it free.
func TestACopiedWebhooksKeyIsItsRequests(t *testing.T) {
	w := newWorld(t)
	wf := w.create(copiedFlow)
	w.lostBeforeItsPost(wf.ID, "build-7", `{"text":"built"}`)
	send := func(name, body string) (chat.MessageView, error) {
		return w.runs.PostCopied(context.Background(), wf.ID, []byte(body), integrations.CopiedPost{Once: &onceKey{name: name}})
	}
	if _, err := send("build-7", `{"text":"broken"}`); !errors.Is(err, integrations.ErrKeyReused) {
		t.Errorf("another body: %v, want ErrKeyReused", err)
	}
	w.now = w.now.Add(23 * time.Hour) // the next day
	first, err := send("build-7", `{"text":"built"}`)
	if err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(2 * time.Hour)
	later, err := send("build-7", `{"text":"broken"}`)
	if err != nil || later.ID == first.ID {
		t.Errorf("the key after its 24 hours: %s, %v; want a new message", later.ID, err)
	}
	for err == nil {
		_, err = send(uuid.NewV7().String(), `{"text":"built"}`)
	}
	_, over := send("build-8", `{"text":"built"}`)
	if !errors.Is(err, integrations.ErrRateLimited) || !errors.Is(over, integrations.ErrRateLimited) {
		t.Fatalf("over the hour's runs: %v, %v", err, over)
	}
	w.now = w.now.Add(2 * time.Hour)
	if _, err := send("build-8", `{"text":"built"}`); err != nil {
		t.Errorf("the retry an hour later: %v", err)
	}
}

// A message its run posted that is edited, deleted or removed since comes
// back marked so, and none is posted in its place.
func TestACopiedWebhooksRetryTellsItsMessageChanged(t *testing.T) {
	for name, change := range map[string]func(*fakeChat, uuid.UUID, time.Time){
		"edited": func(c *fakeChat, id uuid.UUID, at time.Time) {
			m := c.messages[id]
			m.EditedAt = &at
			c.messages[id] = m
		},
		"removed": func(c *fakeChat, id uuid.UUID, _ time.Time) { delete(c.messages, id) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(copiedFlow)
			w.lostBeforeItsPost(wf.ID, "build-7", `{"text":"built"}`)
			if err := w.runs.Advance(context.Background(), w.webhookRuns(wf.ID)[0].ID); err != nil {
				t.Fatal(err)
			}
			id := w.chat.posted()[0].id
			change(w.chat, id, w.now)
			got, err := w.runs.PostCopied(context.Background(), wf.ID, []byte(`{"text":"built"}`), integrations.CopiedPost{Once: &onceKey{name: "build-7"}})
			if err != nil || got.ID != id || (got.EditedAt == nil && got.DeletedAt == nil) {
				t.Errorf("%+v, %v; want %s, changed", got, err, id)
			}
			if posts := w.chat.posted(); len(posts) != 1 {
				t.Errorf("posts %+v, want one", posts)
			}
		})
	}
}
