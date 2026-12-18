// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package schema

import (
	"encoding/json/v2"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
)

// InteractionAnswers are answer rows as chat's type.
func InteractionAnswers(rows []gen.ChatInteractionAnswer) ([]chat.InteractionAnswer, error) {
	out := make([]chat.InteractionAnswer, len(rows))
	for i, r := range rows {
		a, err := InteractionAnswer(r)
		if err != nil {
			return nil, err
		}
		out[i] = a
	}
	return out, nil
}

// InteractionAnswer is an answer row as chat's type.
func InteractionAnswer(r gen.ChatInteractionAnswer) (chat.InteractionAnswer, error) {
	a := chat.InteractionAnswer{MessageID: r.MessageID, UserID: r.UserID, Action: r.Action, AnsweredAt: r.AnsweredAt}
	if err := json.Unmarshal(r.Values, &a.Values); err != nil {
		return chat.InteractionAnswer{}, fmt.Errorf("answer values of %s: %w", r.MessageID, err)
	}
	return a, nil
}

// ClosedCounts are the counts, raw, of an anonymous poll that voters
// voted on as readers see them: nil while it is open (voters NULL) and
// where fewer than chat.CountsFrom voted.
func ClosedCounts(voters pgtype.Int4, raw []byte) (map[string]int, error) {
	if !voters.Valid || voters.Int32 < chat.CountsFrom {
		return nil, nil
	}
	out := map[string]int{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("an anonymous poll's counts: %w", err)
	}
	return out, nil
}

// SealedBallot is a ballot row as chat's type.
func SealedBallot(r gen.ChatSealedBallot) chat.SealedBallot {
	return chat.SealedBallot{MessageID: r.MessageID, UserID: r.UserID, Ciphertext: r.Ciphertext, CastAt: r.CastAt}
}
