// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mlsgroups

import (
	_ "embed"
	"encoding/json/v2"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
)

// joins are what a browser's ts-mls makes: a device's external commit into
// a group at epoch 0, and the same device's rejoin from epoch 1, which
// also removes its earlier leaf.
//
//go:embed testdata/joins.json
var joins []byte

// The server finds the joining leaf's name and key in a browser's own bytes.
func TestABrowsersExternalCommitNamesItsDevice(t *testing.T) {
	var f struct {
		Commit     []byte `json:"commit"`
		GroupInfo  []byte `json:"groupInfo"`
		Rejoin     []byte `json:"rejoin"`
		RejoinInfo []byte `json:"rejoinInfo"`
		SignedBy   []byte `json:"signedBy"`
	}
	if err := json.Unmarshal(joins, &f); err != nil {
		t.Fatal(err)
	}
	group := GroupID(uuid.MustParse("0190a000-0000-7000-8000-000000000001"), 0)
	d := devices.Device{
		ID: uuid.MustParse("0190a000-0000-7000-8000-000000000022"), UserID: uuid.MustParse("0190a000-0000-7000-8000-000000000012"),
		SignatureKey: f.SignedBy,
	}
	for name, in := range map[string]NewCommit{
		"join":   {Commit: f.Commit, GroupInfo: f.GroupInfo, External: true},
		"rejoin": {Epoch: 1, Commit: f.Rejoin, GroupInfo: f.RejoinInfo, External: true},
	} {
		if err := in.framed(group, d); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		other := d
		other.SignatureKey = f.SignedBy[1:]
		if err := in.framed(group, other); err == nil {
			t.Errorf("%s: taken with another key", name)
		}
	}
}
