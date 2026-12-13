// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// executables are the first bytes of a Mach-O, ELF or Windows PE file.
var executables = [][]byte{
	{0xfe, 0xed, 0xfa, 0xce}, {0xce, 0xfa, 0xed, 0xfe}, {0xfe, 0xed, 0xfa, 0xcf}, {0xcf, 0xfa, 0xed, 0xfe},
	{0xca, 0xfe, 0xba, 0xbe}, {0x7f, 'E', 'L', 'F'}, {'M', 'Z'},
}

// A go build in a command's folder leaves its binary there; the release
// builds every binary, so none is committed (rho-kit's check-no-binaries).
func TestNoExecutableIsCommitted(t *testing.T) {
	root := openRoot(t)
	out, err := exec.CommandContext(t.Context(), "git", "-C", "../..", "ls-files", "-z").Output()
	if err != nil {
		t.Fatal(err)
	}
	// Reading the index ties a cached result to it: a newly staged file
	// runs the check again.
	if index, err := exec.CommandContext(t.Context(), "git", "-C", "../..", "rev-parse", "--path-format=absolute", "--git-path", "index").Output(); err == nil {
		_, _ = os.ReadFile(strings.TrimSpace(string(index)))
	}
	for name := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		f, err := root.Open(name)
		if err != nil {
			continue // deleted in the working tree
		}
		head := make([]byte, 4)
		n, _ := io.ReadFull(f, head)
		_ = f.Close()
		for _, magic := range executables {
			if bytes.HasPrefix(head[:n], magic) {
				t.Errorf("%s is an executable; build it, do not commit it", name)
			}
		}
	}
}
