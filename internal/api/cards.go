// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api

import "encoding/json/v2"

// CardsOf maps a message's cards to the contract's MessageCard; nil for
// none. rich.Card's JSON is MessageCard's, so the cards map by their JSON
// and the contract needs no hand-kept copy of each field.
func CardsOf[T any](cards []T) *[]MessageCard {
	if len(cards) == 0 {
		return nil
	}
	var out []MessageCard
	raw, err := json.Marshal(cards)
	if err != nil || json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return &out
}
