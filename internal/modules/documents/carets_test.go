// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Where a person is in a document goes to its conversation at once and at
// most once a second; that they left is never held back by that.
func TestACaretIsShownToTheConversation(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	show := func(c documents.Caret) {
		t.Helper()
		if err := f.Service.Show(f.ada, d.ID, c); err != nil {
			t.Fatal(err)
		}
	}
	show(documents.Caret{Version: 3, Anchor: 1, Head: 5})
	show(documents.Caret{Version: 3, Anchor: 2, Head: 2})
	show(documents.Caret{Version: 3, Left: true})
	sent := f.Live.Sent()
	where := `{"anchor":1,"channelId":"` + f.channel.String() + `","documentId":"` + d.ID.String() + `","head":5,"type":"document.caret","userId":"` + f.adaID.String() + `","version":3}`
	left := `{"channelId":"` + f.channel.String() + `","documentId":"` + d.ID.String() + `","type":"document.caret","userId":"` + f.adaID.String() + `","version":3}`
	if len(sent) != 2 || sent[0].Topic != chat.ChannelTopic(f.channel) || sent[0].Payload != where || sent[1].Payload != left {
		t.Errorf("sent %+v", sent)
	}
	f.Now = f.Now.Add(documents.CaretEvery + time.Millisecond)
	show(documents.Caret{Version: 4, Anchor: 7, Head: 7})
	if n := len(f.Live.Sent()); n != 1 {
		t.Errorf("a second later: %d sent", n)
	}
	if n := len(f.Store.Events()); n != 1 {
		t.Errorf("%d stored events, want the document's creation alone", n)
	}
}

func TestACaretIsRefused(t *testing.T) {
	f := newTeam(t)
	d := f.Document(f.ada, f.channel, "Plan")
	if err := f.Service.Show(f.eve, d.ID, documents.Caret{}); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("someone outside: %v", err)
	}
	if err := f.Service.Show(f.ada, d.ID, documents.Caret{Anchor: -1}); !errors.Is(err, documents.ErrInvalidInput) {
		t.Errorf("a position before the text: %v", err)
	}
	if sent := f.Live.Sent(); len(sent) != 0 {
		t.Errorf("sent %+v", sent)
	}
}
