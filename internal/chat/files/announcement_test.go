// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
)

// A reader uploads a file only for a reply it may write: while readers
// reply in threads, never once they do not.
func TestReadersUploadOnlyForTheirReplies(t *testing.T) {
	h := newHarness(t)
	owner, reader, c := h.Announced(chat.DefaultPosting())
	upload := func() error {
		_, err := h.service.Upload(reader, c.ID, chat.Upload{Name: "a.txt", ContentType: "text/plain", Body: strings.NewReader("a")})
		return err
	}
	if err := upload(); err != nil {
		t.Errorf("while readers reply: %v", err)
	}
	if _, err := h.Channels.UpdateChannel(owner, c.ID, channels.ChannelChange{ReaderReplies: new(false)}); err != nil {
		t.Fatal(err)
	}
	if err := upload(); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("once they do not: %v", err)
	}
}
