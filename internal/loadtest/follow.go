// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"context"
	"maps"
	"net/http"
	"net/url"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// byID is the most conversations or threads one listMyChannels?id= or
// listMyThreads?root= names.
const byID = 100

// ask has the person follow the positions once the window that the
// first costly event since the last opened closes (costlyWindow), as the
// web app's invalidator does; staleThreads has it load the followed
// threads list again at the same time.
func (p *person) ask() { p.due(func(d *dues) { d.positions = true }) }

func (p *person) staleThreads() { p.due(func(d *dues) { d.threads = true }) }

// resync is a reconnect that may have missed events: once the window
// closes, every chat query on screen refetches (chatKeys.all): the list
// whole, the followed threads and the loaded pages.
func (p *person) resync() { p.due(func(d *dues) { d.resync = true }) }

// dues are the costly refetches the open window holds.
type dues struct{ positions, threads, resync bool }

func (p *person) due(mark func(*dues)) {
	p.mu.Lock()
	mark(&p.dues)
	p.mu.Unlock()
	p.follows.ask()
}

// wakeFollower hands the closed window to the follower: one sync at a
// time; a window that closes meanwhile makes one more.
func (p *person) wakeFollower() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *person) follower(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.wake:
		}
		p.mu.Lock()
		d := p.dues
		p.dues = dues{}
		p.mu.Unlock()
		if d.resync {
			_ = p.loadList(ctx)
			p.readPages(ctx)
		}
		if d.threads || d.resync {
			_ = p.loadThreads(ctx)
		}
		if d.positions {
			_ = p.follow(ctx)
		}
	}
}

// follow asks what moved since the cursor, patches the entries whose
// head says it all, and refetches the others and the threads that moved.
func (p *person) follow(ctx context.Context) error {
	p.mu.Lock()
	cursor := p.cursor
	p.mu.Unlock()
	path := "/sync"
	if cursor != "" {
		path += "?cursor=" + url.QueryEscape(cursor)
	}
	var s api.Sync
	if err := p.do(ctx, call{op: "syncChanges", method: http.MethodGet, path: path, out: &s}); err != nil {
		return err
	}
	p.mu.Lock()
	p.cursor = s.Cursor
	held := make(map[string]int64, len(p.threads))
	for id, t := range p.threads {
		held[id] = t.Seq
	}
	list := maps.Clone(p.list)
	p.mu.Unlock()
	hadCursor := cursor != ""
	if err := p.followThreads(ctx, s, held); err != nil {
		return err
	}
	if (s.Reset && hadCursor) || wholeList(s) {
		return p.loadList(ctx)
	}
	refetch, patch := moved(list, s)
	p.mu.Lock()
	for id, h := range patch {
		if e, ok := p.list[id]; ok {
			p.list[id] = patched(e, h)
		}
	}
	p.mu.Unlock()
	for _, ids := range batches(refetch, byID) {
		if err := p.refreshEntries(ctx, ids); err != nil {
			return err
		}
	}
	return nil
}

func (p *person) followThreads(ctx context.Context, s api.Sync, held map[string]int64) error {
	if threadsAnew(s) {
		return p.loadThreads(ctx)
	}
	for _, roots := range batches(movedThreads(held, s), byID) {
		if err := p.refreshThreads(ctx, roots); err != nil {
			return err
		}
	}
	return nil
}

// loadList loads the conversation list whole, page by page.
func (p *person) loadList(ctx context.Context) error {
	list := map[string]api.Channel{}
	cursor := ""
	for {
		q := url.Values{"limit": {"100"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page api.ChannelList
		if err := p.do(ctx, call{op: "listMyChannels", method: http.MethodGet, path: "/channels?" + q.Encode(), out: &page}); err != nil {
			return err
		}
		for _, e := range page.Items {
			list[e.Id.String()] = e
		}
		if page.NextCursor == nil || *page.NextCursor == "" {
			break
		}
		cursor = *page.NextCursor
	}
	p.mu.Lock()
	p.list = list
	p.mu.Unlock()
	return nil
}

// refreshEntries refetches the entries of ids; one left out is no longer
// the person's.
func (p *person) refreshEntries(ctx context.Context, ids []string) error {
	var page api.ChannelList
	if err := p.do(ctx, call{op: "listMyChannels?id", method: http.MethodGet, path: "/channels?" + url.Values{"id": ids}.Encode(), out: &page}); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, id := range ids {
		delete(p.list, id)
	}
	for _, e := range page.Items {
		p.list[e.Id.String()] = e
	}
	return nil
}

// loadThreads loads the first page of the followed threads, as the
// threads view does.
func (p *person) loadThreads(ctx context.Context) error {
	var page api.FollowedThreadList
	if err := p.do(ctx, call{op: "listMyThreads", method: http.MethodGet, path: "/threads?limit=50", out: &page}); err != nil {
		return err
	}
	threads := map[string]api.FollowedThread{}
	for _, t := range page.Items {
		threads[t.Root.Id.String()] = t
	}
	p.mu.Lock()
	p.threads = threads
	p.mu.Unlock()
	return nil
}

// refreshThreads refetches the threads of roots. A browser reads a thread
// only while it is open, which the virtual people never have.
func (p *person) refreshThreads(ctx context.Context, roots []string) error {
	var page api.FollowedThreadList
	if err := p.do(ctx, call{op: "listMyThreads?root", method: http.MethodGet, path: "/threads?" + url.Values{"root": roots}.Encode(), out: &page}); err != nil {
		return err
	}
	p.mu.Lock()
	for _, id := range roots {
		delete(p.threads, id)
	}
	for _, t := range page.Items {
		p.threads[t.Root.Id.String()] = t
	}
	p.mu.Unlock()
	return nil
}
