// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"slices"
	"uuid"
)

// CanRead: members read the whole channel, and everyone signed in but a
// guest reads public channels (ADR 0019), unless the call presents an
// invocation's read handle (identity.Principal.ReadsPublic). An agent
// that is no member reads only what its invocations' grants read, never
// past the message that asked, even with the whole conversation granted;
// every path it takes checks each message (Reads, Within, Bounds), so
// CanRead is false for it.
func (a Access) CanRead() bool {
	return a.readsAll()
}

// readsAll is whether the caller reads every message of the channel: as
// a member, or as a public channel's reader.
func (a Access) readsAll() bool {
	return a.Joined() || a.Channel.Kind == KindPublic && a.Caller.ReadsPublic()
}

// Reads reports whether the caller reads m: everything a member or a
// public channel's reader reads, an agent that is no member only what one
// of its invocations' grants reads (Invocation.Reads).
func (a Access) Reads(m Message) bool {
	return a.readsAll() || slices.ContainsFunc(a.Invocations, func(i Invocation) bool { return i.Reads(m) })
}

// Writes reports whether the caller may write the reply: a member may
// write any of its own, an agent that is no member only an open
// invocation's reply.
func (a Access) Writes(replyID uuid.UUID) bool {
	return a.Joined() || slices.ContainsFunc(a.Invocations, func(i Invocation) bool { return i.ReplyID == replyID })
}

// Bounds is what the caller reads for a store's query to filter by: nil
// for one who reads the whole channel, else its invocations' grants.
func (a Access) Bounds() *ReadBounds {
	if a.readsAll() {
		return nil
	}
	b := bounds(a.Invocations)
	return &b
}

// Within keeps of messages those the caller reads (Reads).
func (a Access) Within(messages []Message) []Message {
	if a.readsAll() {
		return messages
	}
	return slices.DeleteFunc(slices.Clone(messages), func(m Message) bool { return !a.Reads(m) })
}
