// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templates

import "errors"

// The errors of the module; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: no template has the id.
	ErrNotFound = errors.New("templates: not found")
)
