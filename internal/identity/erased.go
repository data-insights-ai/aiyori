// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"slices"
	"uuid"
)

// Erased reports whether u is an erased account: an erasure keeps a
// person's row without its address (records.Service.EraseAccount).
func (u User) Erased() bool { return u.Kind == KindPerson && u.Email == "" }

// ErasedAmong returns the ids of ids that are erased accounts, given the
// accounts identity knows of them (records.Service.AccountsOf): those it
// keeps erased and those it no longer knows. A module that kept an
// account's data for a legal hold finishes its erasure by them once the
// hold is released.
func ErasedAmong(ids []uuid.UUID, known []User) []uuid.UUID {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool {
		return slices.ContainsFunc(known, func(u User) bool { return u.ID == id && !u.Erased() })
	})
}
