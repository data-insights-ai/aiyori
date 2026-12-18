// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"errors"
	"fmt"
	"testing"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The operator reads why `aiyori invite` issued no link: a refusal the API
// would tell any client is safe to log; any other error stays redacted.
func TestTheOperatorReadsAnInvitationsRefusal(t *testing.T) {
	refused := fmt.Errorf("%w: role: the account has the role member", identity.ErrInvalidInput)
	got := redact.SafeMessages(refusal(refused))
	if got != "invite: "+refused.Error() {
		t.Errorf("the refusal's safe message is %q", got)
	}

	failed := refusal(errors.New("dial tcp 10.0.0.5:5432: connection refused"))
	if msg := redact.SafeMessages(failed); msg != "" {
		t.Errorf("another error is logged as %q", msg)
	}
}
