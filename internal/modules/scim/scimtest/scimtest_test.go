// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scimtest

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
)

func TestEveryRecordedSequenceIsReplayed(t *testing.T) {
	files, err := fs.Glob(sequences, "testdata/*.json")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		names = append(names, strings.TrimSuffix(strings.TrimPrefix(f, "testdata/"), ".json"))
	}
	if !slices.Equal(slices.Sorted(slices.Values(names)), slices.Sorted(slices.Values(Sequences))) {
		t.Fatalf("files %v, listed %v", names, Sequences)
	}
}
