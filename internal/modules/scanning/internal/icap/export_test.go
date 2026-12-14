// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package icap

// SetHooks orders the writer's report after the reader's answer; tests
// call it and undo it with the function it returns.
func SetHooks(send, read func()) func() {
	afterSend, afterRead = send, read
	return func() { afterSend, afterRead = nil, nil }
}
