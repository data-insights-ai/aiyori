// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Named is a channel's name and topic as a caller read them, which its
// change is made on (ChannelChange.Was).
type Named struct{ Name, Topic string }

// moved refuses a change made on another name or topic than c's, asked in
// the channel's lock; never without w.
func (w *Named) moved(c chat.Channel) error {
	if w == nil || w.Name == c.Name && w.Topic == c.Topic {
		return nil
	}
	return fmt.Errorf("%w: its name or topic changed meanwhile", chat.ErrConflict)
}
