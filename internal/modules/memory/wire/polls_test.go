// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/record"
)

// A poll's decision a full record cannot take is logged as a warning with
// the channel and the poll, and not tried again; any other failure is.
func TestAPollDecisionAFullRecordCannotTakeIsLogged(t *testing.T) {
	var out bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&out, nil))
	channel, message := uuid.NewV7(), uuid.NewV7()
	payload := []byte(`{"channelId":"` + channel.String() + `","messageId":"` + message.String() + `"}`)
	fail := errors.New("down")
	var got error
	hear := pollClosed(logger, func(_ context.Context, id uuid.UUID) error {
		if id != message {
			t.Errorf("heard %v, want the poll %v", id, message)
		}
		return got
	})
	got = record.ErrFull
	if err := hear(t.Context(), payload); err != nil {
		t.Errorf("a full record: %v, want no retry", err)
	}
	line := out.String()
	if !strings.Contains(line, "level=WARN") || !strings.Contains(line, channel.String()) || !strings.Contains(line, message.String()) {
		t.Errorf("logged %q", line)
	}
	got = fail
	if err := hear(t.Context(), payload); !errors.Is(err, fail) {
		t.Errorf("a failure: %v, want it tried again", err)
	}
}
