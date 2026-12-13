// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package maybe reads the optional values that the generated API types
// and database rows carry as pointers. It is a leaf that imports nothing,
// so the cores and the modules share the one copy.
package maybe

// Value is what p points to, or the zero value when p is nil: a field
// left out of a request, or a NULL column, means the zero value.
func Value[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

// Of points to v, or is nil when v is the zero value: the inverse of
// Value, for an optional field of a response.
func Of[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}
