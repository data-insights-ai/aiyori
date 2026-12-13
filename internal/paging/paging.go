// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package paging holds the rules every paged list of the API shares: the
// bounds of a page's size and the reading of a cursor. It is a leaf that
// imports nothing of Aiyori, so the cores (identity, notify, chat) and the
// modules use the same copy across the boundary that keeps a core from
// importing internal/module.
package paging

import (
	"fmt"
	"uuid"
)

// The size of a page when a request names none, and the largest; one rule
// for every list, so a client learns it once.
const (
	defaultLimit = 50
	maxLimit     = 200
)

// Limit is the page size a request asks for, within the bounds: the
// default for none, at most the largest.
func Limit(limit int) int {
	if limit <= 0 {
		return defaultLimit
	}
	return min(limit, maxLimit)
}

// Cursor reads an optional page cursor that is the id of the last item
// of the previous page; none starts at the first page. A cursor this API
// did not give is invalid, the caller's own error for bad input wrapped,
// so its HTTP adapter answers 400 as for any other field.
func Cursor(raw *string, invalid error) (uuid.UUID, error) {
	if raw == nil || *raw == "" {
		return uuid.UUID{}, nil
	}
	id, err := uuid.Parse(*raw)
	if err != nil {
		return uuid.UUID{}, InvalidCursor(invalid)
	}
	return id, nil
}

// InvalidCursor is the error of a cursor this API did not give, invalid
// (the caller's error for bad input) wrapped, with the text every list
// answers alike.
func InvalidCursor(invalid error) error {
	return fmt.Errorf("%w: cursor: not one this API gave", invalid)
}
