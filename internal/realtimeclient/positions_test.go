// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtimeclient_test

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/data-insights-ai/aiyori/internal/realtimeclient"
)

// recovering is a node that hands each command it reads to asked and
// answers it with the next of replies (a connect, a publication, a
// subscribe), then closes.
func recovering(asked chan<- map[string]any, replies ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		ctx := r.Context()
		for _, reply := range replies {
			if !strings.HasPrefix(reply, `{"push"`) {
				_, got, err := conn.Read(ctx)
				var cmd map[string]any
				if err != nil || json.Unmarshal(got, &cmd) != nil {
					return
				}
				asked <- cmd
			}
			if conn.Write(ctx, websocket.MessageText, []byte(reply)) != nil {
				return
			}
		}
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}
}

func connectAt(
	ctx context.Context, t *testing.T, url string, at *realtimeclient.Positions, hear func(realtimeclient.Push),
) (realtimeclient.Result, realtimeclient.Sub) {
	t.Helper()
	c, err := realtimeclient.Dial(ctx, url, realtimeclient.Options{Hear: hear, Positions: at})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	res, err := c.Connect(ctx, "t", "test")
	if err != nil {
		t.Fatal(err)
	}
	sub, err := c.Subscribe(ctx, "channel:x")
	if err != nil {
		t.Fatal(err)
	}
	<-c.Done()
	return res, sub
}

// A second connection asks to recover each topic from the offset the
// first one heard last, and hears what was recovered.
func TestAConnectionRecoversWhereTheLastOneStood(t *testing.T) {
	asked := make(chan map[string]any, 8)
	first := httptest.NewServer(recovering(asked,
		`{"id":1,"connect":{"client":"c1","subs":{"user:u":{"recoverable":true,"epoch":"e","offset":4}}}}`,
		`{"id":2,"subscribe":{"recoverable":true,"epoch":"f","offset":1}}`,
		`{"push":{"channel":"user:u","pub":{"data":{},"offset":5}}}`+"\n"+`{"push":{"channel":"channel:x","pub":{"data":{},"offset":2}}}`))
	defer first.Close()
	// No deadline of its own: every wait ends on an event, and go test's
	// timeout catches a hang, however slowly the machine runs.
	ctx := t.Context()
	at := realtimeclient.NewPositions()
	connectAt(ctx, t, "ws"+strings.TrimPrefix(first.URL, "http"), at, func(realtimeclient.Push) {})
	if c := <-asked; len(c["connect"].(map[string]any)["subs"].(map[string]any)) != 0 {
		t.Errorf("the first connect recovered %v", c)
	}
	if c := <-asked; c["subscribe"].(map[string]any)["recover"] != nil {
		t.Errorf("the first subscribe recovered %v", c)
	}

	second := httptest.NewServer(recovering(asked,
		`{"id":1,"connect":{"client":"c2","subs":{"user:u":{"recoverable":true,"epoch":"e","offset":6,"was_recovering":true,`+
			`"recovered":true,"publications":[{"data":{"n":6},"offset":6}]}}}}`,
		`{"id":2,"subscribe":{"recoverable":true,"epoch":"f","offset":2,"was_recovering":true,"recovered":false}}`))
	defer second.Close()
	var heard []realtimeclient.Push
	res, sub := connectAt(ctx, t, "ws"+strings.TrimPrefix(second.URL, "http"), at, func(p realtimeclient.Push) { heard = append(heard, p) })
	want := map[string]any{"recover": true, "epoch": "e", "offset": float64(5)}
	if c := <-asked; !equal(c["connect"].(map[string]any)["subs"].(map[string]any)["user:u"], want) {
		t.Errorf("the connect asked %v, want user:u from %v", c, want)
	}
	want = map[string]any{"channel": "channel:x", "recover": true, "epoch": "f", "offset": float64(2)}
	if c := <-asked; !equal(c["subscribe"], want) {
		t.Errorf("the subscribe asked %v, want %v", c, want)
	}
	if !res.Subs["user:u"].Recovered || sub.Recovered || !sub.WasRecovering {
		t.Errorf("recovered: connect %+v, subscribe %+v", res.Subs, sub)
	}
	if len(heard) != 1 || heard[0].Channel != "user:u" || heard[0].Pub.Offset != 6 {
		t.Errorf("heard %+v, want the recovered publication", heard)
	}
}

func equal(a, b any) bool {
	x, _ := json.Marshal(a, json.Deterministic(true))
	y, _ := json.Marshal(b, json.Deterministic(true))
	return string(x) == string(y)
}
