// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package icap

// ErrEarlyAnswer is the writer's failure when the scanner answered first.
var ErrEarlyAnswer = errEarlyAnswer

// Hooks order the writer and the reader of an exchange (see hooks).
type Hooks struct{ Sent, Told, Read, Waiting func() }

// SetHooks sets the hooks; tests undo it with the function it returns.
func SetHooks(h Hooks) func() {
	hooks.sent, hooks.told, hooks.read, hooks.waiting = h.Sent, h.Told, h.Read, h.Waiting
	return func() { hooks.sent, hooks.told, hooks.read, hooks.waiting = nil, nil, nil, nil }
}
