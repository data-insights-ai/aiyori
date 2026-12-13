// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/realtimeclient"
)

// costOf is what a person asks the API for after the events, at once and
// when the window closes, as the web app's keys of them would: the n
// requests expected, and any more already asked.
func costOf(t *testing.T, n int, events ...event) []string {
	t.Helper()
	asked := make(chan string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"cursor":"c","reset":false,"channels":[],"changes":[],"threads":[]}`))
	}))
	defer srv.Close()
	fc := newFakeClock()
	r := &runner{client: &client{http: srv.Client(), origin: srv.URL}, lags: newLags(func(time.Duration) {}), chance: newChance(1)}
	p := &person{
		run: r, acct: &account{ID: "me"}, open: "open",
		wake: make(chan struct{}, 1), list: map[string]api.Channel{}, threads: map[string]api.FollowedThread{},
	}
	p.follows = &windowed{clock: fc.clock(), length: costlyWindow, run: p.wakeFollower}
	p.reads = &throttled{clock: fc.clock(), every: newestEvery, run: func() { p.readPages(t.Context()) }}
	go p.follower(t.Context())
	for _, e := range events {
		p.heard(t.Context(), e, time.Now())
	}
	fc.to(fc.at, costlyWindow)
	var got []string
	for len(got) < n {
		select {
		case path := <-asked:
			got = append(got, path)
		case <-t.Context().Done():
			t.Fatalf("asked only %v", got)
		}
	}
	select { // one more already there is one too many
	case path := <-asked:
		got = append(got, path)
	default:
	}
	slices.Sort(got)
	return got
}

func TestAnEventCostsWhatItCostsTheWebApp(t *testing.T) {
	newest := "GET /api/v1/channels/open/messages"
	for _, tc := range []struct {
		name   string
		events []event
		want   []string
	}{
		{"a message in the open conversation", []event{{Type: "message.posted", ChannelID: "open", MessageID: "m", UserID: "u"}},
			[]string{newest, "GET /api/v1/sync"}},
		{"a reply in it", []event{{Type: "message.posted", ChannelID: "open", MessageID: "m", UserID: "u", ThreadRootID: "r"}},
			[]string{newest, "GET /api/v1/sync"}},
		{"a reaction in it", []event{{Type: "reaction.added", ChannelID: "open", MessageID: "m", UserID: "u"}},
			[]string{newest, "GET /api/v1/threads"}},
		{"positions that moved, twice in a window", []event{{Type: "channel.advanced", ChannelID: "x"}, {Type: "thread.advanced", ChannelID: "x", ThreadRootID: "r"}},
			[]string{"GET /api/v1/sync"}},
		{"a reconnect", []event{{Type: "resync"}},
			[]string{"GET /api/v1/channels", newest, "GET /api/v1/threads"}},
	} {
		if got := costOf(t, len(tc.want), tc.events...); !slices.Equal(got, sortedCopy(tc.want)) {
			t.Errorf("%s: asked %v, want %v", tc.name, got, sortedCopy(tc.want))
		}
	}
}

func sortedCopy(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

// As the page: a topic subscribed again resyncs only when the server
// could not recover what came in between.
func TestOnlyAnUnrecoveredTopicResyncs(t *testing.T) {
	rec := NewRecorder(time.Now)
	p := &person{run: &runner{rec: rec}, seen: map[string]bool{}, follows: &windowed{clock: newFakeClock().clock(), length: costlyWindow, run: func() {}}}
	p.subscribed("user:u", realtimeclient.Sub{})
	p.subscribed("user:u", realtimeclient.Sub{WasRecovering: true, Recovered: true})
	if p.dues.resync {
		t.Fatal("a first or a recovered subscription resynced")
	}
	p.subscribed("user:u", realtimeclient.Sub{WasRecovering: true})
	if !p.dues.resync {
		t.Error("an unrecovered subscription did not resync")
	}
	if w := rec.Cut(); w.Events["recovered"] != 1 || w.Events["not recovered"] != 1 {
		t.Errorf("events %v", w.Events)
	}
}

// A server-side subscription the server pushes again, as after rejoining
// a large conversation, resyncs like any other: a push never recovers.
func TestAPushedSubscriptionOfATopicSeenBeforeResyncs(t *testing.T) {
	rec := NewRecorder(time.Now)
	p := &person{run: &runner{rec: rec}, seen: map[string]bool{}, follows: &windowed{clock: newFakeClock().clock(), length: costlyWindow, run: func() {}}}
	p.handle(context.Background(), realtimeclient.Push{Channel: "head:c", Subscribe: &realtimeclient.Sub{}}, time.Now())
	if p.dues.resync {
		t.Fatal("a first pushed subscription resynced")
	}
	p.handle(context.Background(), realtimeclient.Push{Channel: "head:c", Subscribe: &realtimeclient.Sub{}}, time.Now())
	if !p.dues.resync {
		t.Error("a pushed subscription of a topic seen before did not resync")
	}
}
