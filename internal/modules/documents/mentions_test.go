// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// mentioning is a commit that writes mentions at the start of the first
// paragraph.
func mentioning(version int, ids ...string) documents.NewCommit {
	nodes := ""
	for i, id := range ids {
		if i > 0 {
			nodes += ","
		}
		nodes += fmt.Sprintf(`{"type":"mention","attrs":{"id":%q}}`, id)
	}
	return documents.NewCommit{
		Version: version, Ref: uuid.NewV7(), Schema: documents.SchemaVersion,
		Steps: jsontext.Value(`[{"stepType":"replace","from":1,"to":1,"slice":{"content":[` + nodes + `]}}]`),
	}
}

// told are the mentions notify was asked to tell of since the last call,
// by whom they are for.
func (f team) told() map[uuid.UUID][]notify.Request {
	out := map[uuid.UUID][]notify.Request{}
	for _, m := range f.Stack.Store.Notices() {
		if r, ok := m.(notify.Request); ok && len(r.Recipients) == 1 && r.Recipients[0].Source == notify.SourceMention {
			out[r.Recipients[0].UserID] = append(out[r.Recipients[0].UserID], r)
		}
	}
	return out
}

func (f team) paused() {
	f.T.Helper()
	f.Now = f.Now.Add(time.Hour)
	f.saved()
}

// Whoever a text mentions hears of it once the edits pause, from the one
// who wrote it and not from the document's author, as news of that moment.
func TestAMentionTellsOnceEditsPause(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, mentioning(0, f.benID.String()))
	f.Send(f.ben, d.ID, mentioning(1, f.adaID.String()))
	if n := f.saved(); n != 0 || len(f.told()) != 0 {
		t.Error("told while people write")
	}
	f.paused()
	told := f.told()
	ben, ada := told[f.benID], told[f.adaID]
	if len(ben) != 1 || ben[0].ActorID != f.adaID || ben[0].MessageID != d.MessageID || !ben[0].NewsAt.Equal(f.Now) {
		t.Errorf("ben hears %+v", ben)
	}
	if len(ada) != 1 || ada[0].ActorID != f.benID {
		t.Errorf("ada hears %+v", ada)
	}

	f.Send(f.ada, d.ID, mentioning(2, f.benID.String()))
	f.paused()
	if got := f.told(); len(got) != 0 {
		t.Errorf("ben is told again of the same document: %+v", got)
	}
}

// A mention reaches nobody outside the conversation, not its own writer,
// no whole channel, and nobody once it is gone before the edits pause.
func TestWhomAMentionDoesNotTell(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ada, d.ID, mentioning(0, f.eveID.String(), f.adaID.String(), "channel", "here"))
	f.Send(f.ada, d.ID, mentioning(1, f.benID.String()))
	f.Send(f.ada, d.ID, documents.NewCommit{
		Version: 2, Ref: uuid.NewV7(), Schema: documents.SchemaVersion, Steps: jsontext.Value(`[{"stepType":"replace","from":1,"to":2}]`),
	})
	f.paused()
	if got := f.told(); len(got) != 0 {
		t.Errorf("told %+v", got)
	}
	if got := f.versions(d.ID); len(got) != 1 {
		t.Errorf("versions: %+v", got)
	}
}

// Who left a public channel reads it on, but tells nobody in it any more;
// nor does anyone in an archived one. The version is kept.
func TestAMentionWhereItsWriterMayNotPostTellsNobody(t *testing.T) {
	f := newTeam(t)
	for name, end := range map[string]func(channel uuid.UUID) error{
		"left": func(channel uuid.UUID) error { return f.Channels.RemoveMember(f.ada, channel, f.benID) },
		"archived": func(channel uuid.UUID) error {
			_, err := f.Channels.UpdateChannel(f.ada, channel, channels.ChannelChange{Archived: new(true)})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			channel := f.Channel(f.ada, "public-"+name, chat.KindPublic).ID
			f.Joined(f.ada, channel, f.benID)
			d := f.Document(f.ada, channel, "Plan")
			f.Send(f.ben, d.ID, mentioning(0, f.adaID.String()))
			if err := end(channel); err != nil {
				t.Fatal(err)
			}
			f.paused()
			if got := f.told(); len(got) != 0 || len(f.versions(d.ID)) != 1 {
				t.Errorf("ada hears %+v", got)
			}
		})
	}
}

// An account disabled before the edits pause tells nobody any more.
func TestAMentionByADisabledAccountTellsNobody(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ben, d.ID, mentioning(0, f.adaID.String()))
	f.Accounts[f.benID] = false
	f.paused()
	if got := f.told(); len(got) != 0 || len(f.versions(d.ID)) != 1 {
		t.Errorf("ada hears %+v", got)
	}
}

// Someone who left a private channel tells nobody either.
func TestAMentionOfSomeoneWhoLeftTellsNobody(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	f.Send(f.ben, d.ID, mentioning(0, f.adaID.String()))
	if err := f.Channels.RemoveMember(f.ada, f.channel, f.benID); err != nil {
		t.Fatal(err)
	}
	f.paused()
	if got := f.told(); len(got) != 0 || len(f.versions(d.ID)) != 1 {
		t.Errorf("ada hears %+v", got)
	}
}
