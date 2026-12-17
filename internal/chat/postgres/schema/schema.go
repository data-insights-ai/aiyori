// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package schema turns the rows of chat's schema into chat's types and the
// database's errors into chat's, for every store on the schema: the
// parent's and its sub-packages (search, records).
package schema

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Err turns "no rows" into chat.ErrNotFound and a unique violation
// (a taken name or direct key) into chat.ErrConflict; the text names the
// field, never the value.
func Err(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.ErrNotFound
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		if pg.ConstraintName == "channels_name" {
			return fmt.Errorf("%w: name: taken by another channel", chat.ErrConflict)
		}
		if pg.ConstraintName == "labels_name" {
			return fmt.Errorf("%w: name: taken by another label", chat.ErrConflict)
		}
		if pg.ConstraintName == "messages_answer_once" {
			return chat.ErrAnsweredOnce
		}
		return chat.ErrConflict // a direct key: OpenDirect looks the winner up
	}
	return err
}

// One is Err of a change, and chat.ErrNotFound when it changed no row.
func One(n int64, err error) error {
	if err != nil {
		return Err(err)
	}
	if n == 0 {
		return chat.ErrNotFound
	}
	return nil
}

// Time stores the zero time as NULL.
func Time(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// NonNil keeps a filter an empty array, never NULL, which the queries
// read as "any".
func NonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// likeEscaper makes a text match itself in ILIKE, whose default escape is
// the backslash.
var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// Like is text escaped for ILIKE, where it matches only itself.
func Like(text string) string { return likeEscaper.Replace(text) }
