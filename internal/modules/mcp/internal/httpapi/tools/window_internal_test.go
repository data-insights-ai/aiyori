// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import "testing"

// keepLast holds the window of read_conversation around: its backing
// array stays a small multiple of the window, however long the scan.
func TestTheWindowStaysSmall(t *testing.T) {
	var window []int
	for i := range 100_000 {
		window = keepLast(append(window, i), 3)
	}
	if len(window) != 3 || window[0] != 99_997 || cap(window) > 8 {
		t.Errorf("window %v, capacity %d", window, cap(window))
	}
}
