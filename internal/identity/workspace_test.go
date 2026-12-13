// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"context"
	"testing"
	"time"
)

func TestMembersAtCountsEnabledPeople(t *testing.T) {
	h := newHarness(t)
	h.admin()
	h.advance(time.Hour)
	h.member()
	counts, err := h.service.MembersAt(context.Background(), []time.Time{h.now.Add(-time.Minute), h.now.Add(time.Minute)})
	if err != nil || counts[0] != 1 || counts[1] != 2 {
		t.Errorf("members %v, %v", counts, err)
	}
}
