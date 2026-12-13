// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"strings"
	"testing"
)

// Only what came into the inbox or was sent is mail; a draft, spam,
// trash or chat never is.
func TestOnlyInboxOrSentIsMail(t *testing.T) {
	for labels, want := range map[string]bool{
		"INBOX": true, "SENT": true, "INBOX UNREAD": true,
		"DRAFT": false, "SENT DRAFT": false, "INBOX SPAM": false, "TRASH": false, "CHAT": false, "CATEGORY_UPDATES": false, "": false,
	} {
		if got := isMail(strings.Fields(labels)); got != want {
			t.Errorf("%q: %v", labels, got)
		}
	}
}
