// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package callquestion

import (
	"bytes"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Posting is how long after its question was noted a job may still post
// it: longer than a job of a run lasts (the jobs' Timeout).
const Posting = 6 * time.Minute

// Question is what one message asks: for the call of the step's effect as
// Digest says it, the yes of Who.
type Question struct {
	Effect uuid.UUID
	Digest string
	Who    uuid.UUID
}

// NewID is the id of a message that asks q, posted at now. All but its
// time is q's own, so what a run noted says which question it is
// (workflows.AskStore, NoteQuestion).
func (q Question) NewID(now time.Time) uuid.UUID {
	return chat.MessageIDAt(now, "workflows.callQuestion", q.Effect.String(), q.Digest, q.Who.String())
}

// Reader is a message as the workflow's owner reads it, nil for none.
type Reader func(uuid.UUID) (*chat.MessageView, error)

// Asked is the message that asks q already, of those the run noted; zero
// for none, so q is to be asked now. One closed without an answer asks no
// more: another question, or another person's, replaced it. Nor does one
// that is gone, or whose job never came to post it (Posting).
func (q Question) Asked(noted []uuid.UUID, read Reader, now time.Time) (uuid.UUID, error) {
	if id, err := q.former(noted, read); err != nil || id != (uuid.UUID{}) {
		return id, err
	}
	fresh, lost := q.NewID(now), q.NewID(now.Add(-Posting))
	for _, id := range noted {
		if !bytes.Equal(id[6:], fresh[6:]) {
			continue
		}
		m, err := read(id)
		if err != nil {
			return uuid.UUID{}, err
		}
		if m != nil && stands(*m) || m == nil && id.Compare(lost) > 0 {
			return id, nil
		}
	}
	return uuid.UUID{}, nil
}

// former is the message a release up to 0.6.1 asked q with, or noted and
// is about to post, so nobody is asked twice after the update. Its ids
// are hashes in no order. It can go once no run that began under 0.6.1
// is open.
func (q Question) former(noted []uuid.UUID, read Reader) (uuid.UUID, error) {
	for n := 0; ; n++ {
		id := notify.DerivedID(q.Effect, fmt.Sprintf("workflows.callQuestion:%s:%d", q.Digest, n), q.Who)
		m, err := read(id)
		if err != nil {
			return uuid.UUID{}, err
		}
		if m != nil && stands(*m) || m == nil && slices.Contains(noted, id) {
			return id, nil
		}
		if m == nil {
			return uuid.UUID{}, nil
		}
	}
}

// stands reports whether m still asks, or holds its answer.
func stands(m chat.MessageView) bool {
	return m.Interaction == nil || !m.Interaction.Closed() || m.Interaction.Answers.Count > 0
}
