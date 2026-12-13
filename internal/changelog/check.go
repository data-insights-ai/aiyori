// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"errors"
	"fmt"
)

// Check returns an error naming every commit whose message is not a
// Conventional Commit.
func Check(commits []Commit) error {
	var errs []error
	for _, c := range commits {
		if _, err := ParseText(c.Text); err != nil {
			errs = append(errs, fmt.Errorf("%.12s %q: %w", c.Hash, c.Subject(), err))
		}
	}
	return errors.Join(errs...)
}
