// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Named is a channel's name and topic as a caller read them, which its
// change is made on (ChannelChange.Was).
type Named struct{ Name, Topic string }

// named is c with the change's name and topic. One made on another name or
// topic than c's is refused; asked in the channel's lock.
func (change ChannelChange) named(c chat.Channel) (chat.Channel, error) {
	if was := change.Was; was != nil && (was.Name != c.Name || was.Topic != c.Topic) {
		return chat.Channel{}, fmt.Errorf("%w: its name or topic changed meanwhile", chat.ErrConflict)
	}
	var err error
	if change.Name != nil {
		if c.Name, err = chat.NormalizeChannelName(*change.Name); err != nil {
			return chat.Channel{}, err
		}
	}
	if change.Topic != nil {
		c.Topic, err = chat.NormalizeTopic(*change.Topic)
	}
	return c, err
}
