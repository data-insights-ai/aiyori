// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/personaldata"
)

// Personal is what the module keeps of one person (personaldata.Personal).
type Personal = personaldata.Personal

// PersonalData reads the person's part for their export. It checks no
// caller; compliance's export does.
func (s *Service) PersonalData(ctx context.Context, person uuid.UUID) (Personal, error) {
	return s.personal.PersonalData(ctx, person)
}

// ErasePerson removes the person from the module under the holds' lock,
// keeping what a hold keeps (personaldata.Service.ErasePerson). It checks
// no caller.
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) error {
	return s.personal.ErasePerson(ctx, person)
}

// ForgetErased finishes the erasures a legal hold held back. It checks no
// caller; compliance's retention does.
func (s *Service) ForgetErased(ctx context.Context) error { return s.personal.ForgetErased(ctx) }

// ForgetAskersBefore puts Nobody in place of the askers of the invocations
// created before before, but those a hold keeps; it says how many.
func (s *Service) ForgetAskersBefore(ctx context.Context, before time.Time) (int, error) {
	return s.personal.ForgetAskersBefore(ctx, before)
}
