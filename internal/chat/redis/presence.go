// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package redis keeps the chat module's presence in Redis: who has a
// realtime connection, who was active lately and the typing interval, and
// it carries the replicas' batches of presence states (States).
// All of it may be lost (docs/adr/0007-redis-and-postgres.md); every
// entry carries its end, so a replica that dies leaves nothing for long.
package redis

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"uuid"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/chat/presence"
)

// Prefix is where the api keeps presence; tests pass their own.
const Prefix = "chat:presence:"

// sweepBatch bounds what one sweep takes; the next takes the rest.
const sweepBatch = 500

// putBackTimeout bounds returning taken connections after a failed sweep.
const putBackTimeout = 2 * time.Second

// takeExpired removes and returns the members of a sorted set whose score
// (their end, in milliseconds) has passed. One script, so of replicas
// sweeping at once each member goes to one.
var takeExpired = goredis.NewScript(`
local m = redis.call('ZRANGE', KEYS[1], '-inf', ARGV[1], 'BYSCORE', 'LIMIT', 0, ARGV[2])
if #m > 0 then redis.call('ZREM', KEYS[1], unpack(m)) end
return m`)

// touch sets a member's end and reports whether it had none that was
// still running: then the account was idle.
var touch = goredis.NewScript(`
local old = redis.call('ZSCORE', KEYS[1], ARGV[1])
redis.call('ZADD', KEYS[1], ARGV[2], ARGV[1])
if old and tonumber(old) > tonumber(ARGV[3]) then return 0 end
return 1`)

// Presence implements presence.Live. Keys under the prefix:
//
//	conns:<user>  sorted set of the account's connection ids by end
//	ends          sorted set of "<user>/<connection>" by end, to sweep
//	active        sorted set of accounts by the end of their activity
//	attend:<user> the end of the account's attending, which Redis expires then
//	allow:<key>   a marker that lives one window (Allow)
type Presence struct {
	client goredis.Cmdable
	prefix string
}

// NewPresence returns presence on client under prefix.
func NewPresence(client goredis.Cmdable, prefix string) *Presence {
	return &Presence{client: client, prefix: prefix}
}

func ms(t time.Time) string { return strconv.FormatInt(t.UnixMilli(), 10) }

func (p *Presence) conns(id uuid.UUID) string { return p.prefix + "conns:" + id.String() }

// live counts an account's connections that end after now.
func (p *Presence) live(ctx context.Context, c goredis.Cmdable, id uuid.UUID, now time.Time) *goredis.IntCmd {
	return c.ZCount(ctx, p.conns(id), "("+ms(now), "+inf")
}

// add records connections until until, in both sets at once.
func (p *Presence) add(ctx context.Context, conns []presence.Connection, until time.Time) error {
	_, err := p.client.TxPipelined(ctx, func(tx goredis.Pipeliner) error {
		score := float64(until.UnixMilli())
		for _, c := range conns {
			tx.ZAdd(ctx, p.conns(c.UserID), goredis.Z{Score: score, Member: c.ID})
			tx.PExpireAt(ctx, p.conns(c.UserID), until)
			tx.ZAdd(ctx, p.prefix+"ends", goredis.Z{Score: score, Member: c.UserID.String() + "/" + c.ID})
		}
		return nil
	})
	return err
}

// Connect implements presence.Live.
func (p *Presence) Connect(ctx context.Context, c presence.Connection, now, until time.Time) (bool, error) {
	before, err := p.live(ctx, p.client, c.UserID, now).Result()
	if err != nil {
		return false, fmt.Errorf("count connections: %w", err)
	}
	if err := p.add(ctx, []presence.Connection{c}, until); err != nil {
		return false, fmt.Errorf("add connection: %w", err)
	}
	return before == 0, nil
}

// Renew implements presence.Live.
func (p *Presence) Renew(ctx context.Context, conns []presence.Connection, until time.Time) error {
	return p.add(ctx, conns, until)
}

// Disconnect implements presence.Live.
func (p *Presence) Disconnect(ctx context.Context, c presence.Connection, now time.Time) (bool, error) {
	var removed *goredis.IntCmd
	var left *goredis.IntCmd
	_, err := p.client.TxPipelined(ctx, func(tx goredis.Pipeliner) error {
		removed = tx.ZRem(ctx, p.conns(c.UserID), c.ID)
		tx.ZRem(ctx, p.prefix+"ends", c.UserID.String()+"/"+c.ID)
		left = p.live(ctx, tx, c.UserID, now)
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("remove connection: %w", err)
	}
	return removed.Val() == 1 && left.Val() == 0, nil
}

// Touch implements presence.Live.
func (p *Presence) Touch(ctx context.Context, userID uuid.UUID, now, until time.Time) (bool, error) {
	wasIdle, err := touch.Run(ctx, p.client, []string{p.prefix + "active"}, userID.String(), ms(until), ms(now)).Int()
	if err != nil {
		return false, fmt.Errorf("touch: %w", err)
	}
	return wasIdle == 1, nil
}

func (p *Presence) attend(id uuid.UUID) string { return p.prefix + "attend:" + id.String() }

// Attend implements presence.Live.
func (p *Presence) Attend(ctx context.Context, userID uuid.UUID, now, until time.Time) error {
	var err error
	if until.After(now) {
		err = p.client.Set(ctx, p.attend(userID), ms(until), until.Sub(now)).Err()
	} else {
		err = p.client.Del(ctx, p.attend(userID)).Err()
	}
	if err != nil {
		return fmt.Errorf("attend: %w", err)
	}
	return nil
}

// Sweep implements presence.Live. The connections it takes are put
// back when a later step fails, so the next sweep tells of them: taken and
// lost, their accounts would stay online in every browser.
func (p *Presence) Sweep(ctx context.Context, now time.Time) (offline, idle []uuid.UUID, err error) {
	ended, err := takeExpired.Run(ctx, p.client, []string{p.prefix + "ends"}, ms(now), sweepBatch).StringSlice()
	if err != nil {
		return nil, nil, fmt.Errorf("sweep connections: %w", err)
	}
	defer func() {
		if err != nil && len(ended) > 0 {
			// Put back even when ctx ran out, which may be why it failed.
			back, cancel := context.WithTimeout(context.WithoutCancel(ctx), putBackTimeout)
			defer cancel()
			err = errors.Join(err, p.putBack(back, ended, now))
		}
	}()
	if offline, err = p.endConnections(ctx, ended, now); err != nil {
		return nil, nil, err
	}
	gone, err := takeExpired.Run(ctx, p.client, []string{p.prefix + "active"}, ms(now), sweepBatch).StringSlice()
	if err != nil {
		return nil, nil, fmt.Errorf("sweep activity: %w", err)
	}
	for _, user := range gone {
		if id, err := uuid.Parse(user); err == nil {
			idle = append(idle, id)
		}
	}
	return offline, idle, nil
}

// endConnections removes ended connections from their accounts and
// returns the accounts left with none.
func (p *Presence) endConnections(ctx context.Context, ended []string, now time.Time) ([]uuid.UUID, error) {
	var offline []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, member := range ended {
		user, conn, _ := strings.Cut(member, "/")
		id, err := uuid.Parse(user)
		if err != nil {
			continue
		}
		if err := p.client.ZRem(ctx, p.conns(id), conn).Err(); err != nil {
			return nil, fmt.Errorf("sweep connection: %w", err)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		n, err := p.live(ctx, p.client, id, now).Result()
		if err != nil {
			return nil, fmt.Errorf("count connections: %w", err)
		}
		if n == 0 {
			offline = append(offline, id)
		}
	}
	return offline, nil
}

// putBack returns taken connections to the sweep set, ended at now, so
// the next sweep takes them again.
func (p *Presence) putBack(ctx context.Context, ended []string, now time.Time) error {
	members := make([]goredis.Z, len(ended))
	for i, m := range ended {
		members[i] = goredis.Z{Score: float64(now.UnixMilli()), Member: m}
	}
	if err := p.client.ZAdd(ctx, p.prefix+"ends", members...).Err(); err != nil {
		return fmt.Errorf("put back ended connections: %w", err)
	}
	return nil
}

// Liveness implements presence.Live.
func (p *Presence) Liveness(ctx context.Context, ids []uuid.UUID, now time.Time) (map[uuid.UUID]presence.Liveness, error) {
	counts := make([]*goredis.IntCmd, len(ids))
	ends := make([]*goredis.FloatCmd, len(ids))
	attends := make([]*goredis.StringCmd, len(ids))
	_, err := p.client.Pipelined(ctx, func(pipe goredis.Pipeliner) error {
		for i, id := range ids {
			counts[i] = p.live(ctx, pipe, id, now)
			ends[i] = pipe.ZScore(ctx, p.prefix+"active", id.String())
			attends[i] = pipe.Get(ctx, p.attend(id))
		}
		return nil
	})
	if err != nil && err != goredis.Nil { //nolint:errorlint // a pipeline returns the first error unwrapped
		return nil, fmt.Errorf("read presence: %w", err)
	}
	out := make(map[uuid.UUID]presence.Liveness, len(ids))
	for i, id := range ids {
		end, endErr := ends[i].Result()
		attend, attendErr := attends[i].Int64()
		out[id] = presence.Liveness{
			Connected: counts[i].Val() > 0,
			Active:    endErr == nil && int64(end) > now.UnixMilli(),
			Attending: attendErr == nil && attend > now.UnixMilli(),
		}
	}
	return out, nil
}

// Allow implements presence.Live.
func (p *Presence) Allow(ctx context.Context, key string, window time.Duration) (bool, error) {
	ok, err := p.client.SetNX(ctx, p.prefix+"allow:"+key, "1", window).Result()
	if err != nil {
		return false, fmt.Errorf("allow: %w", err)
	}
	return ok, nil
}
