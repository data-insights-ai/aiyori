// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"errors"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A sealed message's id is the browser's UUIDv7, which its ciphertext
// binds; a plain message takes none.
func TestASealedMessageNamesItsID(t *testing.T) {
	s := &chat.Sealed{Ciphertext: "x", Epoch: 1}
	v7, v4 := types.UUID(uuid.NewV7()), types.UUID(uuid.NewV4())
	if id, err := sealedID(s, &v7); err != nil || id != uuid.UUID(v7) {
		t.Errorf("a UUIDv7: %v, %v", id, err)
	}
	for name, c := range map[string]struct {
		s  *chat.Sealed
		id *types.UUID
	}{"none": {s, nil}, "a UUIDv4": {s, &v4}, "on a plain message": {nil, &v7}} {
		if _, err := sealedID(c.s, c.id); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if id, err := sealedID(nil, nil); err != nil || id != (uuid.UUID{}) {
		t.Errorf("plain: %v, %v", id, err)
	}
}
