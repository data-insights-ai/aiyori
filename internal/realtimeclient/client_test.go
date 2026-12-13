// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtimeclient_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/data-insights-ai/aiyori/internal/realtimeclient"
)

// centrifuge is a Centrifuge node of one script: it takes the connect,
// pings with the connect's reply, sends a push after the pong, refuses
// the next command with 111 and closes with 3501.
func centrifuge(pong chan<- string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "https://chat.example" {
			http.Error(w, "refused", http.StatusForbidden)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		ctx := r.Context()
		if _, got, err := conn.Read(ctx); err != nil || !strings.Contains(string(got), `"token":"t1"`) {
			return
		}
		connected := `{"id":1,"connect":{"client":"c1","expires":true,"ttl":60,"subs":{"user:u1":{"recoverable":true}}}}`
		_ = conn.Write(ctx, websocket.MessageText, []byte(connected+"\n"+`{}`))
		_, got, err := conn.Read(ctx)
		if err != nil {
			return
		}
		pong <- string(got)
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"push":{"channel":"user:u1","pub":{"data":{"type":"channel.advanced"}}}}`))
		if _, _, err := conn.Read(ctx); err == nil {
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"id":2,"error":{"code":111,"message":"too many requests","temporary":true}}`))
		}
		_ = conn.Close(websocket.StatusCode(3501), "bad request")
	}
}

func TestTheClientSpeaksCentrifuge(t *testing.T) {
	pong := make(chan string, 1)
	srv := httptest.NewServer(centrifuge(pong))
	defer srv.Close()
	heard := make(chan realtimeclient.Push, 1)
	// No deadline of its own: every wait ends on an event, and go test's
	// timeout catches a hang, however slowly the machine runs.
	ctx := t.Context()
	c, err := realtimeclient.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), realtimeclient.Options{
		Header: http.Header{"Origin": {"https://chat.example"}}, Hear: func(p realtimeclient.Push) { heard <- p },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	f, err := c.Call(ctx, "connect", map[string]any{"token": "t1"})
	if err != nil || f.Connect == nil || f.Connect.Client != "c1" || f.Connect.TTL != 60 || !f.Connect.Subs["user:u1"].Recoverable {
		t.Fatalf("connect: %+v, %v", f.Connect, err)
	}
	if got := <-pong; got != "{}" {
		t.Errorf("the ping was answered with %q", got)
	}
	if p := <-heard; p.Channel != "user:u1" || p.Pub == nil || !strings.Contains(string(p.Pub.Data), "channel.advanced") {
		t.Errorf("push %+v", p)
	}
	f, err = c.Call(ctx, "subscribe", map[string]any{"channel": "channel:x"})
	if e, ok := realtimeclient.Refused(err); !ok || e.Code != 111 || !e.Temporary || f.Error == nil {
		t.Errorf("a refused command: %+v, %v", f, err)
	}
	<-c.Done()
	if got := websocket.CloseStatus(c.Err()); got != 3501 {
		t.Errorf("closed with %d, want 3501", got)
	}
}
