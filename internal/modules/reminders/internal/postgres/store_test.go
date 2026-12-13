// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import "github.com/data-insights-ai/aiyori/internal/modules/reminders"

var _ reminders.Store = (*Store)(nil)
