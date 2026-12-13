// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package main

import (
	"strings"
	"testing"
)

func TestTheExitCodeSaysWhatWentWrong(t *testing.T) {
	var out, errs strings.Builder
	if code := run(t.Context(), []string{"-h"}, &out, &errs); code != 0 || !strings.Contains(errs.String(), "-people") {
		t.Errorf("-h: %d, %q", code, errs.String())
	}
	if code := run(t.Context(), []string{"-mode", "spike"}, &out, &errs); code != 2 {
		t.Errorf("a wrong mode: %d, want 2", code)
	}
	code := run(t.Context(), []string{"-state", t.TempDir() + "/load.json", "-url", "https://127.0.0.1:1", "-compose", ""}, &out, &errs)
	if code != 1 || !strings.Contains(errs.String(), "-invite") {
		t.Errorf("no admin and no invitation: %d, %q", code, errs.String())
	}
}
