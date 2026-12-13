// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package rich is what a message carries besides its Markdown: an
// interactive part in A2UI's component model (UI) with the checks of its
// answers, and cards from webhooks and imports (Card). It is a leaf of
// the standard library, so chat's message types carry it and every part
// and module checks the same rules.
package rich

import "errors"

// ErrInvalid: a component, card or answer breaks a rule; the text names
// the field. chat.ErrInvalidInput is this error.
var ErrInvalid = errors.New("chat: invalid input")
