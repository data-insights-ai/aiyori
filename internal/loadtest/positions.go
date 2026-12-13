// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"slices"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// The web app's following of positions (ADR 0032,
// web/src/features/chat/positions): an event that says a conversation or
// a followed thread moved asks syncChanges what moved since the cursor,
// patches the entries whose head says it all, and refetches the others
// (listMyChannels?id=) and the threads (listMyThreads?root=) that moved
// or that a personal change names, or the lists whole after a reset or a
// change of the list itself.

// Personal changes that change an entry of the list, or a followed
// thread, besides their positions.
var (
	entryChanges  = []string{"channels.changed", "channel.read", "mention.added"}
	threadChanges = []string{"thread.read", "thread.followed", "thread.unfollowed"}
)

// wholeList reports a change of the list itself, which names no
// conversation: the list loads whole.
func wholeList(s api.Sync) bool {
	return slices.ContainsFunc(s.Changes, func(c api.PersonalChange) bool {
		return c.Kind == "channels.changed" && c.ChannelId == nil
	})
}

// threadsAnew reports whether the followed threads load whole: any reset,
// the first sync's included, or every thread marked read at once.
func threadsAnew(s api.Sync) bool {
	return s.Reset || slices.ContainsFunc(s.Changes, func(c api.PersonalChange) bool {
		return c.Kind == "thread.read" && c.ThreadRootId == nil
	})
}

// What a head that moved asks of an entry (web/src/features/chat/positions,
// asked).
const (
	skip = iota
	patchIt
	refetchIt
)

// asked is what head h asks of the entry had: nothing for a head older
// than the entry's or one that says the same; a refetch for an entry the
// list lacks or that has no head, a direct conversation (it counts its
// unread messages), a moved lastBroadcastSeq or lastMetaSeq, and an entry
// that would turn from read to unread (the server may count nothing
// unread); else a patch from the head.
func asked(had api.Channel, ok bool, h api.ChannelHead) int {
	was := had.Head
	switch {
	case !ok || was == nil:
		return refetchIt
	case h.Seq < was.Seq || sameEntry(*was, h) && was.LastMsgSeq == h.LastMsgSeq && was.ReadSeq == h.ReadSeq:
		return skip
	case had.Kind == api.ChannelKindDirect || !sameEntry(*was, h):
		return refetchIt
	case h.LastMsgSeq > h.ReadSeq && (had.Unread == nil || !*had.Unread):
		return refetchIt
	}
	return patchIt
}

// moved is what moved of the list: the entries to refetch by id and those
// whose new head alone says how they stand (patch, asked), besides those a
// personal change names, which refetch.
func moved(list map[string]api.Channel, s api.Sync) (refetch []string, patch map[string]api.ChannelHead) {
	patch = map[string]api.ChannelHead{}
	for _, h := range s.Channels {
		id := h.ChannelId.String()
		had, ok := list[id]
		switch asked(had, ok, h) {
		case patchIt:
			patch[id] = h
		case refetchIt:
			refetch = append(refetch, id)
		}
	}
	for _, c := range s.Changes {
		if c.ChannelId != nil && slices.Contains(entryChanges, c.Kind) {
			refetch = append(refetch, c.ChannelId.String())
			delete(patch, c.ChannelId.String())
		}
	}
	return distinct(refetch), patch
}

// patched puts head h into entry c (patched): never a head older than the
// entry's; read once the read position is at the newest message, else as
// it was.
func patched(c api.Channel, h api.ChannelHead) api.Channel {
	if c.Head != nil && h.Seq < c.Head.Seq {
		return c
	}
	unread := c.Unread != nil && *c.Unread && h.LastMsgSeq > h.ReadSeq
	c.Head, c.Unread = &h, &unread
	return c
}

// sameEntry: what a mention of the whole channel and a change of the
// conversation itself moved is the same in both heads.
func sameEntry(a, b api.ChannelHead) bool {
	return a.LastBroadcastSeq == b.LastBroadcastSeq && a.LastMetaSeq == b.LastMetaSeq
}

// movedThreads are the followed threads whose position differs from the
// one held or that are not held, and those a personal change names.
func movedThreads(held map[string]int64, s api.Sync) []string {
	var ids []string
	for _, t := range s.Threads {
		if seq, ok := held[t.ThreadRootId.String()]; !ok || seq != t.Seq {
			ids = append(ids, t.ThreadRootId.String())
		}
	}
	for _, c := range s.Changes {
		if c.ThreadRootId != nil && slices.Contains(threadChanges, c.Kind) {
			ids = append(ids, c.ThreadRootId.String())
		}
	}
	return distinct(ids)
}

func distinct(ids []string) []string {
	slices.Sort(ids)
	return slices.Compact(ids)
}

// batches splits ids into runs of at most n, the most one request names.
func batches(ids []string, n int) [][]string {
	var out [][]string
	for len(ids) > 0 {
		k := min(n, len(ids))
		out = append(out, ids[:k])
		ids = ids[k:]
	}
	return out
}
