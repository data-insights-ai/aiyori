// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/scanning"
)

// Each error of the module has its status, and only a malformed field or
// a refusal tells its text.
func TestTheErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		scanning.ErrNotFound: http.StatusNotFound, scanning.ErrForbidden: http.StatusForbidden,
		scanning.ErrInvalidInput: http.StatusUnprocessableEntity,
	} {
		if got, ok := Status(fmt.Errorf("x: %w", err)); !ok || got != want {
			t.Errorf("%v: %d", err, got)
		}
	}
	if _, ok := Status(errors.New("other")); ok {
		t.Error("an error of another mapped")
	}
	if !Detail(scanning.ErrInvalidInput) || Detail(scanning.ErrUnavailable) {
		t.Error("detail")
	}
}

// A member's settings leave out what only an admin reads.
func TestAMembersSettingsLeaveOutTheAdmins(t *testing.T) {
	member := toSettings(scanning.Settings{Mode: scanning.ModeICAP, Host: "scanner.internal", MaxSize: 1 << 20, OverLimit: scanning.OverLimitStore})
	if member.Url != nil || member.Unreachable != nil || member.ReleaseAfterMinutes != nil || member.Host != "scanner.internal" {
		t.Errorf("member %+v", member)
	}
	admin := toSettings(scanning.Settings{Mode: scanning.ModeICAP, Full: true, URL: "icap://scanner.internal/avscan",
		Unreachable: scanning.UnreachableRelease, ReleaseAfter: 90 * time.Minute})
	if admin.Url == nil || *admin.ReleaseAfterMinutes != 90 || *admin.Unreachable != "release" {
		t.Errorf("admin %+v", admin)
	}
}
