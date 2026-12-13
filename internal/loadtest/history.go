// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// The history's shape: posts written at once, reactions per message, how
// often progress is reported, and read positions set at once. Fewer posts
// at once than the api has database connections, so the history does not
// queue for them.
const (
	historyWorkers   = 8
	historyReactions = 0.2
	historyProgress  = 10000
	readWorkers      = 16
)

// seedHistory has the people write cfg.History messages before the run,
// through the API as they would: in their team's channel or the
// company-wide one as the run posts, replies in threads, reactions, and
// each person's read position in both channels somewhere in what was
// written. It goes through the API rather than SQL so every table a post
// touches (positions, outbox, search, threads) is filled as the server
// fills it, and no fixture has to follow the migrations. The state counts
// what was written, so a later run adds only what is missing.
func seedHistory(ctx context.Context, cfg Config, c *client, st *state, out io.Writer) error {
	missing := cfg.History - st.History
	if missing <= 0 {
		return nil
	}
	h := &history{cfg: cfg, c: c, st: st, roots: &roots{by: map[string][]types.UUID{}}, chance: newChance(uint64(time.Now().UnixNano()))}
	h.written.Store(int64(st.History))
	start := time.Now()
	err := each(ctx, missing, historyWorkers, func(int) error { return h.post(ctx, out, start) })
	st.mu.Lock()
	st.History = int(h.written.Load())
	st.mu.Unlock()
	if err != nil {
		return err
	}
	if err := each(ctx, cfg.People, readWorkers, func(i int) error { return h.read(ctx, i) }); err != nil {
		return err
	}
	took := time.Since(start)
	_, _ = fmt.Fprintf(out, "history: %d messages written in %s (%.0f/s), %d reactions, read positions set\n",
		missing, took.Round(time.Second), float64(missing)/took.Seconds(), h.reactions.Load())
	return st.save()
}

// history is one seeding's shared state.
type history struct {
	cfg       Config
	c         *client
	st        *state
	roots     *roots
	chance    *chance
	written   atomic.Int64
	reactions atomic.Int64
}

func (h *history) post(ctx context.Context, out io.Writer, start time.Time) error {
	var i int
	var kind postKind
	h.chance.with(func(r *rand.Rand) { i, kind = r.IntN(h.cfg.People), choosePost(r, h.cfg.Large, h.cfg.Replies) })
	channel := h.st.Teams[teamOf(i, h.cfg.Team)]
	if kind.large {
		channel = h.st.Company
	}
	msg := api.NewMessage{Markdown: fmt.Sprintf("History message from person %d, written before the load test.", i)}
	if root, ok := h.roots.pick(channel, h.chance); kind.reply && ok {
		msg.ThreadRootId = &root
	}
	var posted api.Message
	posting := call{method: http.MethodPost, path: "/channels/" + channel + "/messages", body: msg, out: &posted, session: h.st.People[i].Session, patient: true}
	if err := h.c.do(ctx, posting); err != nil {
		return err
	}
	if msg.ThreadRootId == nil {
		h.roots.add(channel, posted.Id)
	}
	if h.chance.below(historyReactions) {
		if err := h.react(ctx, i, channel); err != nil {
			return err
		}
	}
	if n := h.written.Add(1); n%historyProgress == 0 {
		_, _ = fmt.Fprintf(out, "history: %d of %d messages (%s)\n", n, h.cfg.History, time.Since(start).Round(time.Second))
	}
	return nil
}

// react has a teammate of the poster react to a recent thread start.
func (h *history) react(ctx context.Context, poster int, channel string) error {
	root, ok := h.roots.pick(channel, h.chance)
	if !ok {
		return nil
	}
	other := watched(poster, h.cfg.People, h.cfg.Team)
	if len(other) == 0 {
		return nil
	}
	who := h.st.People[other[h.chance.intN(len(other))]]
	h.reactions.Add(1)
	return h.c.do(ctx, call{method: http.MethodPut, path: "/messages/" + root.String() + "/reactions/" + url.PathEscape("👍"), session: who.Session, patient: true})
}

// read sets the i-th person's read position in both its channels to a
// recent thread start, so some of what came after is unread.
func (h *history) read(ctx context.Context, i int) error {
	for _, channel := range []string{h.st.Teams[teamOf(i, h.cfg.Team)], h.st.Company} {
		root, ok := h.roots.pick(channel, h.chance)
		if !ok {
			continue
		}
		body := api.ReadPosition{MessageId: root}
		reading := call{method: http.MethodPost, path: "/channels/" + channel + "/read", body: body, session: h.st.People[i].Session, patient: true}
		if err := h.c.do(ctx, reading); err != nil {
			return err
		}
	}
	return nil
}
