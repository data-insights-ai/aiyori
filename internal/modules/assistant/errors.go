// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"context"
	"errors"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// The errors the service returns; the HTTP adapter maps each to a status.
// Errors of the identity service (an invalid name or initials) pass
// through unchanged.
var (
	// ErrNotFound: the assistant does not exist, or the caller may not see
	// it (the two look the same from outside).
	ErrNotFound = errors.New("assistant: not found")
	// ErrForbidden: the caller sees it but may not do this.
	ErrForbidden = errors.New("assistant: not allowed")
	// ErrInvalidInput: a field is malformed.
	ErrInvalidInput = errors.New("assistant: invalid input")
	// ErrConflict: the assistant changed since the version the change was
	// made on.
	ErrConflict = errors.New("assistant: changed in the meantime")
	// ErrRateLimited: the caller started too many of something this hour;
	// try again later.
	ErrRateLimited = errors.New("assistant: too many requests")
	// ErrKeyRejected: the provider refused the key, or its quota is used up.
	ErrKeyRejected = errors.New("assistant: the provider refused the key")
	// ErrUnavailable: the provider was busy or unreachable, after retries.
	ErrUnavailable = errors.New("assistant: the provider is unavailable")
)

// ProblemOf is the problem an answer closes with after err.
func ProblemOf(ctx context.Context, err error) chat.AnswerProblem {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return chat.ProblemTimedOut
	case errors.Is(err, ErrKeyRejected):
		return chat.ProblemKeyRejected
	case errors.Is(err, ErrUnavailable):
		return chat.ProblemUnavailable
	default:
		return chat.ProblemFailed
	}
}
