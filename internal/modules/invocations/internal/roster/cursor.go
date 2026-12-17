// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package roster

import (
	"context"
	"encoding/base64"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// part is where in the list a page goes on.
type part byte

const (
	// partAssistants: behind an assistant (key), or at the start.
	partAssistants part = 'a'
	// partServices: at the start of the service accounts.
	partServices part = 's'
	// partEvery: an admin's, at identity's cursor (every).
	partEvery part = 'e'
	// partOwn: a member's own, behind one of them (key).
	partOwn part = 'o'
)

// place is what a cursor carries: the part, and the last agent's key
// there (its name and id) or identity's own cursor.
type place struct {
	part  part
	key   uuid.UUID
	name  string
	every string
}

func keyOf(p part, a Agent) place { return place{part: p, key: a.ID, name: a.DisplayName} }

// The binding of a cursor: its use and its caller, so it opens for none
// else.
func cursorBinding(p identity.Principal) []string {
	return []string{"invocations.agents", p.UserID.String()}
}

// seal is at as an opaque cursor for p.
func (s *Service) seal(ctx context.Context, p identity.Principal, at place) (string, error) {
	plain := []byte{byte(at.part)}
	switch at.part {
	case partAssistants, partOwn:
		plain = append(append(plain, at.key[:]...), at.name...)
	case partEvery:
		plain = append(plain, at.every...)
	}
	sealed, err := s.cursors.Seal(ctx, plain, cursorBinding(p)...)
	if err != nil {
		return "", fmt.Errorf("seal the agents' cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// open is the place a cursor sealed, the start for none. One this API
// did not give p is invalid input.
func (s *Service) open(ctx context.Context, p identity.Principal, cursor string) (place, error) {
	if cursor == "" {
		return place{part: partAssistants}, nil
	}
	sealed, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return place{}, invalidCursor()
	}
	plain, err := s.cursors.Open(ctx, sealed, cursorBinding(p)...)
	if err != nil || len(plain) == 0 {
		return place{}, invalidCursor()
	}
	at, rest := place{part: part(plain[0])}, plain[1:]
	switch at.part {
	case partAssistants, partOwn:
		if len(rest) < len(uuid.UUID{}) {
			return place{}, invalidCursor()
		}
		at.key, at.name = uuid.UUID(rest[:len(uuid.UUID{})]), string(rest[len(uuid.UUID{}):])
	case partEvery:
		at.every = string(rest)
	case partServices:
	default:
		return place{}, invalidCursor()
	}
	return at, nil
}

func invalidCursor() error { return paging.InvalidCursor(invocations.ErrInvalidInput) }
