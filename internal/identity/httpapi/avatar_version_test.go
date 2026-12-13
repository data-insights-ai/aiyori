// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A disabled account's avatar is not served, so its profile names none and
// the browser shows initials instead of asking again and again.
func TestADisabledAccountShowsNoAvatar(t *testing.T) {
	var p identity.Person
	p.Avatar = uuid.NewV7()
	if got := avatarVersion(p); got == nil || *got != p.Avatar.String() {
		t.Fatalf("enabled: got %v, want %s", got, p.Avatar)
	}
	p.Disabled = true
	if got := avatarVersion(p); got != nil {
		t.Fatalf("disabled: got %s, want none", *got)
	}
	if got := avatarVersion(identity.Person{}); got != nil {
		t.Fatalf("no avatar: got %s, want none", *got)
	}
}
