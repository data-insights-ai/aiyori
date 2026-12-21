// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing

import (
	"context"
	"time"
	"uuid"
)

// busiest is how many of the people who started most runs RunUse names.
const busiest = 10

// Requested is how many runs one person started.
type Requested struct {
	PersonID uuid.UUID
	Runs     int
}

// RunUse is the runs each person may start in an hour
// (AI_RUNS_PER_PERSON_PER_HOUR) with the people who started most of them
// in the hour before now, most first.
type RunUse struct {
	PerPersonPerHour int
	People           []Requested
}

// RunUse is the runs' limit with its use, for an admin.
func (s *Service) RunUse(ctx context.Context) (RunUse, error) {
	if _, err := admin(ctx); err != nil {
		return RunUse{}, err
	}
	people, err := s.store.BusiestRequesters(ctx, s.now().Add(-time.Hour), busiest)
	if err != nil {
		return RunUse{}, err
	}
	return RunUse{PerPersonPerHour: s.runsPerHour, People: people}, nil
}
