// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package docs

import (
	"io/fs"
	"testing"
)

// The assistants offer every page of the handbook, which is in English
// only, as the website is.
func TestTheHandbookHasEveryPageInEnglish(t *testing.T) {
	pages, err := fs.Glob(Handbook, "how-to/*/*.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) < 10 {
		t.Fatalf("%d pages", len(pages))
	}
	err = fs.WalkDir(Handbook, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && path != "how-to/use/"+d.Name() && path != "how-to/administer/"+d.Name() {
			t.Errorf("%s is outside the English handbook", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
