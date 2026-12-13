// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package zoom

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// replayWindow is how far an event's timestamp may be from now.
const replayWindow = 5 * time.Minute

// event is what Aiyori reads of a Zoom event.
type event struct {
	Event   string `json:"event"`
	Payload struct {
		PlainToken string `json:"plainToken"`
		Object     struct {
			ID     int64  `json:"id"`
			UUID   string `json:"uuid"`
			HostID string `json:"host_id"`
		} `json:"object"`
	} `json:"payload"`
}

// The headers of an event Zoom signs: the request's time and the
// signature.
const (
	TimestampHeader = "X-Zm-Request-Timestamp"
	SignatureHeader = "X-Zm-Signature"
)

// Verify implements meetings.Client: the signature is
// "v0=" and the hex HMAC-SHA256 of "v0:<timestamp>:<body>" under the
// app's secret token, compared in constant time, and the timestamp (in
// seconds, or milliseconds as Zoom also sends) within replayWindow of now.
func (c *Client) Verify(secret string, e meetings.SignedEvent, now time.Time) error {
	timestamp, signature := http.Header(e.Header).Get(TimestampHeader), http.Header(e.Header).Get(SignatureHeader)
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return egress.ErrBadSignature
	}
	if ts > 1e12 {
		ts /= 1000
	}
	if d := now.Sub(time.Unix(ts, 0)); d > replayWindow || d < -replayWindow {
		return egress.ErrBadSignature
	}
	want := "v0=" + sign(secret, "v0:"+timestamp+":"+string(e.Body))
	if !hmac.Equal([]byte(want), []byte(signature)) {
		return egress.ErrBadSignature
	}
	return nil
}

// Event implements meetings.Client: a URL validation answers with the
// token signed under the secret, a finished transcript names its meeting;
// any other event is nothing to do.
func (c *Client) Event(secret string, body []byte) (meetings.ToolEvent, error) {
	var ev event
	if err := json.Unmarshal(body, &ev); err != nil {
		return meetings.ToolEvent{}, fmt.Errorf("%w: not a Zoom event: %w", meetings.ErrInvalidInput, err)
	}
	switch ev.Event {
	case "endpoint.url_validation":
		answer, err := json.Marshal(map[string]string{"plainToken": ev.Payload.PlainToken, "encryptedToken": sign(secret, ev.Payload.PlainToken)})
		return meetings.ToolEvent{Answer: answer}, err
	case "recording.transcript_completed":
		o := ev.Payload.Object
		if o.UUID == "" || o.HostID == "" {
			return meetings.ToolEvent{}, nil
		}
		return meetings.ToolEvent{Ready: true, HostID: o.HostID, Meeting: strconv.FormatInt(o.ID, 10), Instance: o.UUID}, nil
	}
	return meetings.ToolEvent{}, nil
}

func sign(secret, text string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(text))
	return hex.EncodeToString(mac.Sum(nil))
}
