// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A spending limit pauses until the first of the next month in UTC, across
// a year and from any time zone; a missing key pauses for an hour; the
// refusal time is kept for chat to compare with the last lift.
func TestABillingRefusalPausesUntilWhenItCanPayAgain(t *testing.T) {
	vienna := time.FixedZone("CET", 3600)
	utc := func(y int, m time.Month, d, h, minute int) time.Time {
		return time.Date(y, m, d, h, minute, 0, 0, time.UTC)
	}
	cases := []struct {
		name    string
		problem chat.AnswerProblem
		at      time.Time
		until   time.Time
		reason  chat.PauseReason
	}{
		{"mid-month", chat.ProblemOrganizationLimit, utc(2026, 11, 27, 12, 0), utc(2026, 12, 1, 0, 0), chat.PauseSpendingLimit},
		{"last minute of the year", chat.ProblemPersonLimit, utc(2026, 12, 31, 23, 59), utc(2027, 1, 1, 0, 0), chat.PauseSpendingLimit},
		{"already next month in Vienna", chat.ProblemChannelLimit, time.Date(2027, 2, 1, 0, 30, 0, 0, vienna), utc(2027, 2, 1, 0, 0), chat.PauseSpendingLimit},
		{"no key", chat.ProblemNoOrganizationKey, utc(2026, 11, 27, 12, 0), utc(2026, 11, 27, 13, 0), chat.PauseBilling},
	}
	for _, c := range cases {
		p, ok := billingPause(c.problem, c.at)
		if !ok || !p.Until.Equal(c.until) || p.Reason != c.reason || !p.RefusedAt.Equal(c.at) {
			t.Errorf("%s: %+v %v", c.name, p, ok)
		}
	}
	if _, ok := billingPause(chat.ProblemFailed, time.Now()); ok {
		t.Error("a failed call is no billing pause")
	}
}
