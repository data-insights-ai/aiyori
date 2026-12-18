// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"errors"
	"fmt"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// CommandUsage is how /poll is written, as its menu hints it.
const CommandUsage = "Question | Option | Option"

// ErrUsage says /poll's arguments are not a question and two options or
// more; the caller answers with the usage. It is chat.ErrInvalidInput too.
var ErrUsage = errors.New("usage: /poll " + CommandUsage + ", with 2 options or more")

// Command is the message /poll posts of its arguments: the question and
// the options, parted by "|". The poll keeps chat's defaults (one choice,
// changeable, open); its most options is the workspace's, which Prepare
// checks as for every poll.
func Command(arguments string) (chat.NewMessage, error) {
	var parts []string
	for p := range strings.SplitSeq(arguments, "|") {
		// A "|" at the end, or two in a row, names no option.
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	question := strings.TrimSpace(strings.SplitN(arguments, "|", 2)[0])
	if question == "" || len(parts) < 3 {
		return chat.NewMessage{}, fmt.Errorf("%w: %w", chat.ErrInvalidInput, ErrUsage)
	}
	return chat.NewMessage{Markdown: question, Poll: &chat.NewPoll{Options: parts[1:]}}, nil
}
