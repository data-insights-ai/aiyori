// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import "github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"

var _ scheduledmessages.Store = (*Store)(nil)
