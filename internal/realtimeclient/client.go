// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package realtimeclient is a client of Aiyori's realtime connection
// (getRealtimeToken): Centrifuge's JSON protocol over a WebSocket, as the
// browser's SDK speaks it. Commands carry ids and get their replies, the
// server's pushes go to a callback, and each ping is answered. The
// realtime integration tests (internal/app) and the load test
// (internal/loadtest) use it.
package realtimeclient

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// CallTimeout bounds one command when its context has no earlier deadline.
const CallTimeout = 10 * time.Second

// readLimit bounds one message from the server.
const readLimit = 1 << 20

// Data is a publication's or message's payload, the event's JSON.
type Data struct {
	Data   jsontext.Value `json:"data"`
	Offset uint64         `json:"offset"`
}

// Push is what the server sends unasked: a publication on a topic, a
// message to the connection itself (presence.states), or the end of a
// subscription, whose code from 2500 asks the client to subscribe again.
type Push struct {
	Channel     string `json:"channel"`
	Pub         *Data  `json:"pub"`
	Message     *Data  `json:"message"`
	Subscribe   *Sub   `json:"subscribe"`
	Unsubscribe *struct {
		Code int `json:"code"`
	} `json:"unsubscribe"`
}

// ReplyError is a command's refusal: 109 an expired token, 111 too many
// requests.
type ReplyError struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Temporary bool   `json:"temporary"`
}

func (e *ReplyError) Error() string { return fmt.Sprintf("realtime: %d %s", e.Code, e.Message) }

// Sub is a subscription: one the server made itself (in a connect's
// result or a push) or a subscribe's reply. A recoverable topic says where
// its events stand (epoch, offset); after a subscription that asked to
// recover, whether the events in between were (Recovered) and which they
// are (Publications).
type Sub struct {
	Recoverable   bool   `json:"recoverable"`
	Epoch         string `json:"epoch"`
	Offset        uint64 `json:"offset"`
	WasRecovering bool   `json:"was_recovering"`
	Recovered     bool   `json:"recovered"`
	Publications  []Data `json:"publications"`
}

// Result is a connect's or refresh's reply: the connection's client id,
// whether and when its token expires (TTL in seconds), and the topics the
// server subscribed it to.
type Result struct {
	Client  string         `json:"client"`
	Expires bool           `json:"expires"`
	TTL     int            `json:"ttl"`
	Subs    map[string]Sub `json:"subs"`
}

// Frame is one reply or push.
type Frame struct {
	ID        int         `json:"id"`
	Error     *ReplyError `json:"error"`
	Connect   *Result     `json:"connect"`
	Refresh   *Result     `json:"refresh"`
	Subscribe *Sub        `json:"subscribe"`
	Push      *Push       `json:"push"`
}

// Options are how Dial opens the WebSocket: the HTTP client (its TLS
// roots), the upgrade's headers (Origin, the session cookie), and Hear,
// which gets every push on the connection's reading goroutine, the
// publications a subscription recovered first. Positions, if set, keeps
// where each topic stood, for the next connection to recover from.
type Options struct {
	HTTPClient *http.Client
	Header     http.Header
	Hear       func(Push)
	Positions  *Positions
}

// Conn is one open connection.
type Conn struct {
	ws   *websocket.Conn
	hear func(Push)
	at   *Positions

	mu      sync.Mutex
	next    int
	pending map[int]chan Frame
	topics  map[int]string // of the subscribes waiting for a reply
	done    chan struct{}
	err     error
}

// Dial opens the WebSocket at url (ws or wss, /api/v1/realtime/connection)
// and starts reading it; the caller connects it with Call("connect").
func Dial(ctx context.Context, url string, o Options) (*Conn, error) {
	ws, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPClient: o.HTTPClient, HTTPHeader: o.Header})
	if res != nil && res.Body != nil {
		_ = res.Body.Close() // the upgrade's, empty
	}
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(readLimit)
	hear := o.Hear
	if hear == nil {
		hear = func(Push) {}
	}
	at := o.Positions
	if at == nil {
		at = NewPositions()
	}
	c := &Conn{ws: ws, hear: hear, at: at, pending: map[int]chan Frame{}, topics: map[int]string{}, done: make(chan struct{})}
	go c.read(context.WithoutCancel(ctx))
	return c, nil
}

// Call sends a command and returns its reply; a refusal is the reply's
// Error, returned as the error too.
func (c *Conn) Call(ctx context.Context, command string, body any) (Frame, error) {
	return c.call(ctx, command, body, "")
}

// Connect connects with token as the page does: each server-side topic
// the Positions hold asks to recover from where it stood.
func (c *Conn) Connect(ctx context.Context, token, name string) (Result, error) {
	f, err := c.call(ctx, "connect", map[string]any{"token": token, "name": name, "subs": c.at.server()}, "")
	if err == nil && f.Connect == nil {
		err = errors.New("realtime: connect answered without a result")
	}
	if err != nil {
		return Result{}, err
	}
	return *f.Connect, nil
}

// Subscribe subscribes to topic, recovering from where the Positions say
// it stood.
func (c *Conn) Subscribe(ctx context.Context, topic string) (Sub, error) {
	f, err := c.call(ctx, "subscribe", c.at.subscribe(topic), topic)
	if err == nil && f.Subscribe == nil {
		err = errors.New("realtime: subscribe answered without a result")
	}
	if err != nil {
		return Sub{}, err
	}
	return *f.Subscribe, nil
}

// call sends a command; topic names the one a subscribe is for.
func (c *Conn) call(ctx context.Context, command string, body any, topic string) (Frame, error) {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	c.mu.Lock()
	c.next++
	id := c.next
	wait := make(chan Frame, 1)
	c.pending[id] = wait
	if topic != "" {
		c.topics[id] = topic
	}
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		delete(c.topics, id)
		c.mu.Unlock()
	}()
	data, err := json.Marshal(map[string]any{"id": id, command: body})
	if err != nil {
		return Frame{}, err
	}
	if err := c.ws.Write(ctx, websocket.MessageText, data); err != nil {
		return Frame{}, err
	}
	select {
	case f := <-wait:
		return reply(f)
	case <-c.done:
		// The reader hands a reply over before it reads on, so a reply
		// that came before the end is in wait; select would pick either.
		select {
		case f := <-wait:
			return reply(f)
		default:
			return Frame{}, c.Err()
		}
	case <-ctx.Done():
		return Frame{}, ctx.Err()
	}
}

// reply is a call's answer, its error when the server refused.
func reply(f Frame) (Frame, error) {
	if f.Error != nil {
		return f, f.Error
	}
	return f, nil
}

func (c *Conn) read(ctx context.Context) {
	for {
		_, data, err := c.ws.Read(ctx)
		if err != nil {
			c.end(err)
			return
		}
		for line := range bytes.SplitSeq(bytes.TrimSpace(data), []byte("\n")) {
			if err := c.frame(ctx, line); err != nil {
				c.end(err)
				_ = c.ws.CloseNow()
				return
			}
		}
	}
}

func (c *Conn) frame(ctx context.Context, line []byte) error {
	if string(line) == "{}" { // the server's ping
		ctx, cancel := context.WithTimeout(ctx, CallTimeout)
		defer cancel()
		return c.ws.Write(ctx, websocket.MessageText, []byte("{}"))
	}
	var f Frame
	if err := json.Unmarshal(line, &f); err != nil {
		return fmt.Errorf("realtime: frame %q: %w", line, err)
	}
	if f.ID == 0 {
		if f.Push != nil {
			c.pushed(*f.Push)
		}
		return nil
	}
	c.mu.Lock()
	wait, topic := c.pending[f.ID], c.topics[f.ID]
	c.mu.Unlock()
	c.answered(f, topic)
	if wait != nil {
		wait <- f
	}
	return nil
}

func (c *Conn) end(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = err
		close(c.done)
	}
}

// Done is closed once the connection ended; Err then says why, with the
// server's close code for websocket.CloseStatus.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is why the connection ended, nil while it is open.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close ends the connection at once, as a dropped network does.
func (c *Conn) Close() { _ = c.ws.CloseNow() }

// Refused is err's refusal by the server, if it is one.
func Refused(err error) (*ReplyError, bool) {
	return errors.AsType[*ReplyError](err)
}

// pushed notes where a publication or a server-side subscription leaves
// its topic and hands the push on.
func (c *Conn) pushed(p Push) {
	switch {
	case p.Pub != nil:
		c.at.moved(p.Channel, p.Pub.Offset)
	case p.Subscribe != nil:
		c.subscribed(p.Channel, *p.Subscribe, true)
	}
	c.hear(p)
}

// answered notes the subscriptions a reply made, before the caller and
// any later push hear of them.
func (c *Conn) answered(f Frame, topic string) {
	if f.Connect != nil {
		for t, s := range f.Connect.Subs {
			c.subscribed(t, s, true)
		}
	}
	if f.Subscribe != nil && topic != "" {
		c.subscribed(topic, *f.Subscribe, false)
	}
}

// subscribed hands on what a subscription recovered and notes where its
// topic stands.
func (c *Conn) subscribed(topic string, s Sub, server bool) {
	for _, d := range s.Publications {
		c.hear(Push{Channel: topic, Pub: &d})
	}
	if s.Recoverable {
		c.at.at(topic, s.Epoch, s.Offset, server)
	}
}
