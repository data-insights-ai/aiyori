// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// SignShareEvent signs event with sh's secret as its side does, so tests
// can send the other side events that side would not send.
func SignShareEvent(ctx context.Context, s *Service, sh Share, event []byte) (timestamp, signature string, err error) {
	secret, err := s.shareSecret(ctx, sh)
	if err != nil {
		return "", "", err
	}
	headers, err := egress.Signed(secret, event, s.p.Now, "")
	return headers[egress.HeaderTimestamp], headers[egress.HeaderSignature], err
}

// Speak makes this side speak version for t.
func Speak(t *testing.T, version int) {
	old := speaks
	speaks = version
	t.Cleanup(func() { speaks = old })
}

// RaiseEventVersion makes eventType one that version of the protocol
// brought, for t, so a peer of an older version must not be sent it.
func RaiseEventVersion(t *testing.T, eventType string, version int) {
	old := eventVersions[eventType]
	eventVersions[eventType] = version
	t.Cleanup(func() { eventVersions[eventType] = old })
}
