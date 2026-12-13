// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import (
	"crypto/sha256"
	"encoding/binary"
	"testing"
	"time"
)

// A burst of failing addresses within the backoff never grows the memory
// past its bound.
func TestFailedPicturesStayWithinTheirBound(t *testing.T) {
	var f failedPictures
	now := time.Unix(1_800_000_000, 0)
	for i := range 3 * maxFailedPictures {
		var d [sha256.Size]byte
		binary.BigEndian.PutUint64(d[:], uint64(i))
		f.failed(d, now)
	}
	if len(f.at) > maxFailedPictures {
		t.Errorf("remembers %d failures, want at most %d", len(f.at), maxFailedPictures)
	}
}
