// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"slices"
	"testing"

	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
)

func id(s string) types.UUID { return types.UUID(uuid.MustParse(s)) }

const (
	a = "00000000-0000-0000-0000-00000000000a"
	b = "00000000-0000-0000-0000-00000000000b"
	c = "00000000-0000-0000-0000-00000000000c"
	d = "00000000-0000-0000-0000-00000000000d"
)

// channel is an entry of kind with a head at seq, its newest message at
// msg and read at read, unread as given.
func channel(of string, kind api.ChannelKind, seq, msg, read int64, unread bool) api.Channel {
	return api.Channel{Id: id(of), Kind: kind, Unread: &unread, Head: &api.ChannelHead{ChannelId: id(of), Seq: seq, LastMsgSeq: msg, ReadSeq: read}}
}

func head(of string, seq, msg, read int64) api.ChannelHead {
	return api.ChannelHead{ChannelId: id(of), Seq: seq, LastMsgSeq: msg, ReadSeq: read}
}

// Each case of main's following.ts (asked): what a head that moved asks
// of an entry.
func TestAHeadAsksOfItsEntryAsTheWebAppDoes(t *testing.T) {
	public, direct := api.ChannelKindPublic, api.ChannelKindDirect
	metaMoved := head(a, 9, 8, 8)
	metaMoved.LastMetaSeq = 9
	broadcast := head(a, 9, 9, 5)
	broadcast.LastBroadcastSeq = 9
	for _, tc := range []struct {
		name string
		had  api.Channel
		ok   bool
		h    api.ChannelHead
		want int
	}{
		{"an entry the list lacks", api.Channel{}, false, head(a, 5, 5, 5), refetchIt},
		{"an entry without a head", api.Channel{Id: id(a)}, true, head(a, 5, 5, 5), refetchIt},
		{"a head older than the entry's", channel(a, public, 9, 9, 3, true), true, head(a, 7, 7, 3), skip},
		{"the same head at a later seq", channel(a, public, 5, 5, 5, false), true, head(a, 9, 5, 5), skip},
		{"a direct conversation", channel(a, direct, 5, 5, 3, true), true, head(a, 6, 6, 3), refetchIt},
		{"a changed name or members", channel(a, public, 5, 8, 8, false), true, metaMoved, refetchIt},
		{"a mention of everyone", channel(a, public, 5, 8, 5, true), true, broadcast, refetchIt},
		{"read turning unread", channel(a, public, 5, 5, 5, false), true, head(a, 6, 6, 5), refetchIt},
		{"unread staying unread", channel(a, public, 5, 5, 3, true), true, head(a, 6, 6, 3), patchIt},
		{"unread turning read", channel(a, public, 5, 5, 3, true), true, head(a, 6, 5, 5), patchIt},
		{"a read entry read further", channel(a, public, 5, 5, 4, false), true, head(a, 6, 5, 5), patchIt},
	} {
		if got := asked(tc.had, tc.ok, tc.h); got != tc.want {
			t.Errorf("%s: asked %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestAPersonalChangeRefetchesWhatItNames(t *testing.T) {
	list := map[string]api.Channel{
		a: channel(a, api.ChannelKindPublic, 5, 5, 3, true),
		b: channel(b, api.ChannelKindPublic, 5, 5, 5, false),
	}
	s := api.Sync{
		Channels: []api.ChannelHead{head(a, 6, 6, 3), head(b, 6, 6, 5), head(c, 1, 1, 0)},
		Changes: []api.PersonalChange{
			{Kind: "channel.read", ChannelId: new(id(a))},
			{Kind: "mention.added", ChannelId: new(id(d))},
			{Kind: "message.saved", ChannelId: new(id(b))},
		},
	}
	refetch, patch := moved(list, s)
	if !slices.Equal(refetch, []string{a, b, c, d}) || len(patch) != 0 {
		t.Errorf("refetch %v, patch %v", refetch, patch)
	}
}

// Each case of main's following.ts (patched).
func TestAPatchedEntryTakesItsHead(t *testing.T) {
	unread := channel(a, api.ChannelKindPublic, 5, 5, 3, true)
	if got := patched(unread, head(a, 6, 6, 3)); *got.Unread != true || got.Head.Seq != 6 {
		t.Errorf("unread with more to read: %v at %d", *got.Unread, got.Head.Seq)
	}
	if got := patched(unread, head(a, 6, 5, 5)); *got.Unread {
		t.Error("an entry read to its newest message stayed unread")
	}
	read := channel(a, api.ChannelKindPublic, 5, 5, 5, false)
	if got := patched(read, head(a, 6, 6, 5)); *got.Unread {
		t.Error("a patch turned a read entry unread; only the server does")
	}
	if got := patched(unread, head(a, 4, 4, 4)); got.Head.Seq != 5 || !*got.Unread {
		t.Error("a head older than the entry's was put in")
	}
}

func TestOnlyTheThreadsThatMovedAreRefetched(t *testing.T) {
	held := map[string]int64{a: 4, b: 9}
	s := api.Sync{
		Threads: []api.ThreadHead{{ThreadRootId: id(a), Seq: 4}, {ThreadRootId: id(b), Seq: 10}, {ThreadRootId: id(c), Seq: 1}},
		Changes: []api.PersonalChange{{Kind: "thread.followed", ThreadRootId: new(id(d))}, {Kind: "mention.added", ThreadRootId: new(id(a))}},
	}
	if got := movedThreads(held, s); !slices.Equal(got, []string{b, c, d}) {
		t.Errorf("movedThreads = %v", got)
	}
}

func TestAResetOrAChangeOfTheListLoadsItWhole(t *testing.T) {
	if wholeList(api.Sync{Changes: []api.PersonalChange{{Kind: "channels.changed", ChannelId: new(id(a))}}}) {
		t.Error("a change of one conversation loaded the list whole")
	}
	if !wholeList(api.Sync{Changes: []api.PersonalChange{{Kind: "channels.changed"}}}) {
		t.Error("a change of the list did not load it whole")
	}
	if !threadsAnew(api.Sync{Reset: true}) {
		t.Error("the first sync, a reset, did not load the threads anew")
	}
	everyRead := api.Sync{Changes: []api.PersonalChange{{Kind: "thread.read"}}}
	oneRead := api.Sync{Changes: []api.PersonalChange{{Kind: "thread.read", ThreadRootId: new(id(a))}}}
	if !threadsAnew(everyRead) || threadsAnew(oneRead) {
		t.Error("every thread read must load them anew, one thread read must not")
	}
}

func TestIdsGoInBatches(t *testing.T) {
	ids := make([]string, 250)
	got := batches(ids, 100)
	if len(got) != 3 || len(got[0]) != 100 || len(got[2]) != 50 {
		t.Errorf("batches of 250 by 100: %d, last %d", len(got), len(got[len(got)-1]))
	}
	if batches(nil, 100) != nil {
		t.Error("no ids made a batch")
	}
}
