// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workfiles

import (
	"errors"
	"testing"
)

// A change fits the workspace's bounds after its removals, and never
// makes a path both a file and a folder.
func TestAChangeFitsTheBounds(t *testing.T) {
	current := []Stored{{Path: "a.txt", Size: 6}}
	if _, err := fit(current, []Stored{{Path: "b.txt", Size: 5}}, nil, 10); !errors.Is(err, ErrFull) {
		t.Errorf("over the bound: %v", err)
	}
	ch, err := fit(current, []Stored{{Path: "b.txt", Size: 5}}, []string{"a.txt", "missing"}, 10)
	if err != nil || len(ch.Remove) != 1 || ch.Remove[0] != "a.txt" {
		t.Errorf("change %+v, %v", ch, err)
	}
	if _, err := fit(current, []Stored{{Path: "a.txt/b", Size: 1}}, nil, 10); !errors.Is(err, ErrPath) {
		t.Errorf("a file under a file: %v", err)
	}
}
