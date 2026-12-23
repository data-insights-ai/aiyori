// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"testing"
	"time"
)

func TestWhatACommitCosts(t *testing.T) {
	for _, c := range []struct {
		took time.Duration
		size int
		want int
	}{
		{0, 100, 0}, {120 * time.Millisecond, 100, 2}, {0, 40 << 10, 2}, {50 * time.Millisecond, 16 << 10, 2}, {time.Second, 1 << 20, 20},
	} {
		if got := costOf(c.took, c.size); got != c.want {
			t.Errorf("%v and %d bytes: %d, want %d", c.took, c.size, got, c.want)
		}
	}
}
