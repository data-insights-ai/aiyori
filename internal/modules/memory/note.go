// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"time"
	"uuid"
)

// Note is something a person gives their own assistant to keep:
// a preference or context it reads in their own runs. Only that person
// sees and changes it, admins included.
type Note struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	AssistantID uuid.UUID
	Text        string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
