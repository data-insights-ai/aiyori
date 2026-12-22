// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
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

// onceKey is a request's Idempotency-Key: the message it posted.
type onceKey struct{ posted uuid.UUID }

func (k *onceKey) Posted() uuid.UUID { return k.posted }

func (k *onceKey) Note(_ context.Context, id uuid.UUID) error { k.posted = id; return nil }

// A retry of a request whose answer was lost gets the message its first
// one had the workflow post, and starts no second run.
func TestACopiedWebhooksKeyPostsOnce(t *testing.T) {
	w := newWorld(t)
	wf := w.create(copiedFlow)
	key := &onceKey{}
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
