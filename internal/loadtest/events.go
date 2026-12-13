// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/realtimeclient"
)

// What a person does on its own: how often it reports activity, how many
// recent thread starts of a channel it may reply or react to, the end of
// a subscription that asks to subscribe again, and the newest page's size.
const (
	newestPage    = 50
	activityEvery = time.Minute
	recentRoots   = 20
	resubscribe   = 2500
)

// event is a realtime event's identifiers (web/src/realtime/contract.ts).
type event struct {
	Type         string `json:"type"`
	ChannelID    string `json:"channelId"`
	MessageID    string `json:"messageId"`
	UserID       string `json:"userId"`
	ThreadRootID string `json:"threadRootId"`
}

// hearer handles the pushes of the person's connection, one at a time.
func (p *person) hearer(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-p.events:
			p.handle(ctx, m, time.Now())
		}
	}
}

func (p *person) handle(ctx context.Context, m realtimeclient.Push, at time.Time) {
	switch {
	case m.Subscribe != nil:
		// A server-side subscription pushed again, as after rejoining a
		// large conversation: the page treats it as any subscribe
		// (centrifuge.ts hearServerSide).
		p.subscribed(m.Channel, *m.Subscribe)
	case m.Unsubscribe != nil:
		p.run.rec.Event("unsubscribed")
		if m.Unsubscribe.Code >= resubscribe {
			p.subscribeAgain(ctx, m.Channel)
		}
	case m.Message != nil:
		var e event
		if json.Unmarshal(m.Message.Data, &e) == nil {
			p.run.rec.Event(e.Type)
		}
	case m.Pub != nil:
		var e event
		if json.Unmarshal(m.Pub.Data, &e) != nil {
			return
		}
		p.run.rec.Event(e.Type)
		p.heard(ctx, e, at)
	}
}

// heard costs what the web app's keys of an event cost
// (web/src/features/chat/realtime.ts) with the open conversation's
// newest page, its loaded pages, the conversation list and the followed
// threads on screen: a moved position follows the positions once the
// window closes; a message or a reaction refetches what shows it.
// Channel events come only of the open conversation, the one subscribed.
func (p *person) heard(ctx context.Context, e event, at time.Time) {
	switch {
	case slices.Contains(positionEvents, e.Type):
		p.ask()
	case e.Type == "resync":
		p.resync()
	case e.Type == "message.posted":
		p.posted(ctx, e, at)
	case strings.HasPrefix(e.Type, "reaction.") && e.ChannelID == p.open && e.MessageID != "":
		// reactionKeys: the loaded pages and the followed threads
		// (windowed); the message and the replies have a live query only
		// while a link targets the message or its thread is open, never here.
		go p.readPages(ctx)
		p.staleThreads()
	}
}

// positionEvents make the positions stale (positionsKey).
var positionEvents = []string{"channel.advanced", "thread.advanced", "channels.changed", "channel.read", "mention.added"}

// posted: a new message refetches the newest page (throttled) and marks
// it read; a reply the loaded pages (its first message and the replies
// have a live query only while targeted or open); either follows the
// positions.
func (p *person) posted(ctx context.Context, e event, at time.Time) {
	other := e.UserID != p.acct.ID
	if other {
		p.run.lags.heard(e.MessageID, at)
	}
	switch {
	case e.ChannelID != p.open:
	case e.ThreadRootID != "":
		go p.readPages(ctx)
	case other:
		p.mu.Lock()
		p.latest = e.MessageID
		p.mu.Unlock()
		p.reads.ask()
	default:
		p.reads.ask()
	}
	p.ask()
}

// readPages refetches the open conversation's loaded pages: the newest.
func (p *person) readPages(ctx context.Context) {
	_ = p.do(ctx, call{op: "listMessages", method: http.MethodGet, path: p.newestPath()})
}

func (p *person) newestPath() string {
	return "/channels/" + p.open + "/messages?limit=" + strconv.Itoa(newestPage)
}

// readNewest reads the open conversation's newest page, as the page on
// screen does, and marks read what it showed that was not marked yet.
func (p *person) readNewest(ctx context.Context) {
	if err := p.do(ctx, call{op: "listMessages", method: http.MethodGet, path: p.newestPath()}); err != nil {
		return
	}
	p.mu.Lock()
	latest, due := p.latest, p.latest != p.marked
	p.marked = latest
	p.mu.Unlock()
	id, err := idOf(latest)
	if !due || err != nil {
		return
	}
	_ = p.do(ctx, call{op: "markChannelRead", method: http.MethodPost, path: "/channels/" + p.open + "/read", body: api.ReadPosition{MessageId: id}})
}

func (p *person) subscribeAgain(ctx context.Context, topic string) {
	p.mu.Lock()
	s := p.sock
	p.mu.Unlock()
	if s == nil {
		return
	}
	_ = p.subscribe(ctx, s, topic)
}

// subscribe subscribes s to topic, recovering what came since the last
// subscription to it.
func (p *person) subscribe(ctx context.Context, s *realtimeclient.Conn, topic string) error {
	start := time.Now()
	sub, err := s.Subscribe(ctx, topic)
	p.run.refused("subscribe", time.Since(start), err)
	if err == nil {
		p.subscribed(topic, sub)
	}
	return err
}

// subscribed mirrors the page (web/src/realtime/centrifuge.ts): a topic
// subscribed again that did not recover what came in between resyncs.
func (p *person) subscribed(topic string, sub realtimeclient.Sub) {
	p.mu.Lock()
	again := p.seen[topic]
	p.seen[topic] = true
	p.mu.Unlock()
	switch {
	case !again:
	case sub.WasRecovering && sub.Recovered:
		p.run.rec.Event("recovered")
	default:
		p.run.rec.Event("not recovered")
		p.resync()
	}
}

// post posts a message in its team's channel or the company's, a reply to
// a recent thread start there when kind says so and one exists.
func (p *person) post(ctx context.Context, kind postKind, n int64) {
	channel := p.team
	if kind.large {
		channel = p.run.state.Company
	}
	msg := api.NewMessage{Markdown: fmt.Sprintf("Load test message %d from person %d.", n, p.i)}
	op := "postMessage"
	if root, ok := p.run.roots.pick(channel, p.run.chance); kind.reply && ok {
		msg.ThreadRootId, op = &root, "postReply"
	}
	var posted api.Message
	start := time.Now()
	err := p.do(ctx, call{op: op, method: http.MethodPost, path: "/channels/" + channel + "/messages", body: msg, out: &posted})
	if err != nil {
		return
	}
	p.run.lags.posted(posted.Id.String(), start)
	if msg.ThreadRootId == nil {
		p.run.roots.add(channel, posted.Id)
	}
	p.reportActivity(ctx, start)
}

// react reacts to a recent thread start in its team's channel or, as
// often as it posts there, the company's.
func (p *person) react(ctx context.Context, large bool) {
	channel := p.team
	if large {
		channel = p.run.state.Company
	}
	root, ok := p.run.roots.pick(channel, p.run.chance)
	if !ok {
		return
	}
	_ = p.do(ctx, call{op: "addReaction", method: http.MethodPut, path: "/messages/" + root.String() + "/reactions/" + url.PathEscape("👍")})
}

func (p *person) reportActivity(ctx context.Context, at time.Time) {
	p.mu.Lock()
	due := at.Sub(p.activity) >= activityEvery
	if due {
		p.activity = at
	}
	p.mu.Unlock()
	if due {
		_ = p.do(ctx, call{op: "reportActivity", method: http.MethodPost, path: "/presence/activity", body: api.ActivityReport{Focused: true}})
	}
}

// roots are each channel's recent thread starts, which people reply and
// react to as they would to what they see.
type roots struct {
	mu sync.Mutex
	by map[string][]types.UUID
}

func (r *roots) add(channel string, id types.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := append(r.by[channel], id)
	if len(ids) > recentRoots {
		ids = ids[len(ids)-recentRoots:]
	}
	r.by[channel] = ids
}

func (r *roots) pick(channel string, c *chance) (types.UUID, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := r.by[channel]
	if len(ids) == 0 {
		return types.UUID{}, false
	}
	return ids[c.intN(len(ids))], true
}

func idOf(s string) (types.UUID, error) {
	id, err := uuid.Parse(s)
	return types.UUID(id), err
}
