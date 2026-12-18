// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package refusals are what every part of the invocations module refuses
// with; the root names them once (errors.go), so a caller tells them
// apart whichever part refused.
package refusals

import (
	"errors"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The module's refusals.
var (
	// ErrNotFound: a row that is none, or that the caller may not tell
	// apart from none.
	ErrNotFound = errors.New("invocations: not found")
	// ErrForbidden: a caller without the right.
	ErrForbidden = fmt.Errorf("invocations: %w", identity.ErrForbidden)
	// ErrInvalidInput: a request the operation does not take.
	ErrInvalidInput = errors.New("invocations: invalid input")
	// ErrConflict: a request the state does not allow now.
	ErrConflict = errors.New("invocations: conflict")
)
