// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"fmt"
	"io"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// KeptFile is a file of one JSON line per item, beside the conversation's
// messages.
type KeptFile struct {
	Name  string
	Items []module.HeldItem
}

// kept writes what the modules keep of the conversation outside its
// messages, one JSON Lines file each.
func (x *writer) kept(id uuid.UUID) error {
	files, err := x.src.Kept(x.ctx, x.head.Request.Hold.Rule(), id)
	if err != nil {
		return err
	}
	for _, f := range files {
		var people []uuid.UUID
		for _, item := range f.Items {
			people = append(people, item.People...)
		}
		if err := x.known(people); err != nil {
			return err
		}
		err := x.entry(fmt.Sprintf("conversations/%s/%s", id, f.Name), func(w io.Writer) error {
			for _, item := range f.Items {
				if err := writeLine(w, item.Value); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
