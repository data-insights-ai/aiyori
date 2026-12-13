// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package keyring

import (
	"strings"
	"testing"
)

func TestOlderKeysAreReadNewestFirstAndNoneIsEmpty(t *testing.T) {
	a, b := strings.Repeat("1e", 32), strings.Repeat("2f", 32)
	keys, err := Older("OLDER", "\n"+a+"\n"+b+"\n")
	if err != nil || len(keys) != 2 || keys[0][0] != 0x1e || keys[1][0] != 0x2f {
		t.Errorf("two keys: %v, %v", keys, err)
	}
	for _, empty := range []string{"", "\n", None, " none\n"} {
		keys, err := Older("OLDER", empty)
		if err != nil || len(keys) != 0 {
			t.Errorf("%q: %v, %v", empty, keys, err)
		}
	}
	_, err = Older("OLDER", a+"\n2f2f")
	if err == nil || !strings.Contains(err.Error(), "OLDER must be 64") {
		t.Errorf("short key: %v", err)
	}
}

func TestAKeysIDIsAHashThatDoesNotRevealIt(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	id := ID("p-", key)
	if !strings.HasPrefix(id, "p-") || len(id) != len("p-")+12 || id == ID("p-", []byte(strings.Repeat("l", 32))) {
		t.Errorf("id %q", id)
	}
}
