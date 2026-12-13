// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package queue

import (
	"errors"
	"testing"
	"uuid"
)

// A part that enqueues before the client is built gets an error, not a
// panic, whether its queue holds a client or none at all.
func TestAQueueWithoutClientRefuses(t *testing.T) {
	for _, c := range []*Client{nil, {}} {
		if err := c.Insert(t.Context(), nil, nil); !errors.Is(err, errNoClient) {
			t.Errorf("insert: %v", err)
		}
		if err := c.InsertTx(t.Context(), nil, nil, nil); !errors.Is(err, errNoClient) {
			t.Errorf("insert in tx: %v", err)
		}
		if _, err := c.LiveOf(t.Context(), []string{"k"}, "id", []uuid.UUID{uuid.NewV7()}); !errors.Is(err, errNoClient) {
			t.Errorf("live: %v", err)
		}
	}
}
