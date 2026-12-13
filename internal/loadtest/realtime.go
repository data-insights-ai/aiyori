// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"context"
	"net/http"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/realtimeclient"
)

// realtimePath is where the realtime connection opens (getRealtimeToken).
const realtimePath = "/api/v1/realtime/connection"

// dial opens a connection at origin with the session cookie and the
// page's Origin, as the page would, and connects it with token,
// recovering the topics at holds. hear gets every push, on the
// connection's reading goroutine.
func dial(
	ctx context.Context, hc *http.Client, origin, session, token string, at *realtimeclient.Positions, hear func(realtimeclient.Push),
) (*realtimeclient.Conn, realtimeclient.Result, error) {
	header := http.Header{"Origin": {origin}, "Cookie": {cookieName + "=" + session}}
	url := "wss" + strings.TrimPrefix(origin, "https") + realtimePath
	c, err := realtimeclient.Dial(ctx, url, realtimeclient.Options{HTTPClient: hc, Header: header, Hear: hear, Positions: at})
	if err != nil {
		return nil, realtimeclient.Result{}, err
	}
	res, err := c.Connect(ctx, token, "aiyori-load")
	if err != nil {
		c.Close()
		return nil, res, err
	}
	return c, res, nil
}
