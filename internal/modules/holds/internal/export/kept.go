// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"fmt"
	"io"
	"iter"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// KeptFile is a file of one JSON line per item, beside the conversation's
// messages; without items there is none.
type KeptFile struct {
	Name  string
	Items iter.Seq2[module.HeldItem, error]
}

// kept writes what the modules keep of the conversation outside its
// messages, one JSON Lines file each.
func (x *writer) kept(id uuid.UUID) error {
	for _, f := range x.src.Kept(x.ctx, x.head.Request.Hold.Rule(), id) {
		if err := x.keptFile(fmt.Sprintf("conversations/%s/%s", id, f.Name), f.Items); err != nil {
			return err
		}
	}
	return nil
}

// keptFile writes the items as they are read, since together they may be
// larger than the memory, and no file for none.
func (x *writer) keptFile(name string, items iter.Seq2[module.HeldItem, error]) error {
	next, stop := iter.Pull2(items)
	defer stop()
	item, err, ok := next()
	if !ok || err != nil {
		return err
	}
	return x.entry(name, func(w io.Writer) error {
		for ; ok; item, err, ok = next() {
			if err != nil {
				return err
			}
			if err := writeLine(w, item.Value); err != nil {
				return err
			}
			if err := x.known(item.People); err != nil {
				return err
			}
		}
		return nil
	})
}
