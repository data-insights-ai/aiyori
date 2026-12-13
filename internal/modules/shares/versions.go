// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"
)

// The versions of the shares protocol (ChannelShareProtocolVersion,
// docs/adr/0033-api-compatibility-and-versions.md). A receiver ignores
// members and event types it does not know, and answers an event of a
// version newer than its own with ErrConflict, which the sender retries.
// A side learns the other's version when they connect and stores it on
// the share, and from the answer to every event it sends; it sends no
// event type or meaning newer than that.

// ProtocolVersion is the version this side speaks. A change that only
// adds members keeps it; a new event type or meaning raises it, because a
// receiver of v0.1 answers a type it does not know with 4xx, which its
// sender takes as refused for good (testdata/ freezes what v0.1 sends).
const ProtocolVersion = 1

// speaks is the version this side speaks: ProtocolVersion, which a test
// of a later version raises (export_test.go).
var speaks = ProtocolVersion

// eventVersions is the protocolVersion that brought each event type.
var eventVersions = map[string]int{eventMessage: 1, eventAuthorRemoved: 1, eventEnded: 1}

// WaitingForUpdate is the error of a delivery that waits for the other
// side to update: its version does not know the event yet. It stays
// pending, tried again every waitForUpdate and when an answer of the
// other side names a newer version.
var WaitingForUpdate = "waiting for the other workspace to update"

// waitForUpdate is how long a delivery waits before it checks the other
// side's version again.
const waitForUpdate = time.Hour

// kindEvents is the event type each kind of delivery sends, so a
// delivery waits for the other side's update before its content is read.
var kindEvents = map[ShareDeliveryKind]string{ShareMessage: eventMessage, ShareAuthor: eventAuthorRemoved}

// knows reports whether the version both sides of sh speak knows
// eventType.
func knows(sh Share, eventType string) bool { return eventVersions[eventType] <= spoken(sh) }

// errUnknownToPeer: the other side's version does not know the event.
var errUnknownToPeer = errors.New("shares: the other side's protocol version does not know the event")

// spoken is the version both sides of sh speak: the lower of this side's
// and the one the other side named when connecting (none is 1).
func spoken(sh Share) int { return min(speaks, max(sh.PeerProtocolVersion, 1)) }

// connectVersion is the protocolVersion a connect request names: none
// while it is 1, which none already means, because an inviting side of
// v0.1 refuses a request with a member it does not know.
func connectVersion() int {
	if speaks == 1 {
		return 0
	}
	return speaks
}

// eventAnswer is what a receiver answers an event it took with: its
// protocolVersion (ChannelShareEventReceived). v0.1 answers 204 without a
// body, which means 1.
type eventAnswer struct {
	ProtocolVersion int `json:"protocolVersion,omitzero"`
}

// learnVersion stores the version the other side answered with when it
// is newer than the one stored, so what waits for it goes out.
func (s *Service) learnVersion(ctx context.Context, sh Share, body []byte) error {
	var a eventAnswer
	if len(body) == 0 || json.Unmarshal(body, &a) != nil || a.ProtocolVersion <= max(sh.PeerProtocolVersion, 1) {
		return nil // no answer of a version newer than stored: nothing to learn
	}
	return s.p.Store.RaisePeerProtocolVersion(ctx, sh.ID, a.ProtocolVersion, s.now())
}
