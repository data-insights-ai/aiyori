// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"iter"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// KeptFile is a file of one JSON line per item, beside the conversation's
// messages; without items there is none. Items goes on behind a cursor of
// an item, "" from the start; items with one are split into parts.
type KeptFile struct {
	Name  string
	Items func(after string) iter.Seq2[module.HeldItem, error]
}

// beside writes what a conversation has beside its messages; more says that
// the modules keep more than a part.
func (x *writer) beside(p part, at *position) (more bool, err error) {
	if !at.Opened {
		x.head.Summary.Conversations++
		name := fmt.Sprintf("conversations/%s/channel.json", p.conv.ID)
		if err := x.jsonEntry(name, conversationOf(p.conv, p.members, p.history)); err != nil {
			return false, err
		}
		at.Opened = true
	}
	return x.kept(p.conv.ID, at)
}

// kept writes what the modules keep of the conversation outside its
// messages, JSON Lines files each, up to the end of a full part, and moves
// at on; more says that it stopped there.
func (x *writer) kept(id uuid.UUID, at *position) (more bool, err error) {
	files := x.src.Kept(x.ctx, x.head.Request.Hold.Rule(), id)
	for at.Kept < len(files) {
		after, err := x.keptPart(id, files[at.Kept], *at)
		if err != nil {
			return false, err
		}
		if after != "" {
			at.KeptPart, at.KeptAfter = at.KeptPart+1, after
			return true, nil
		}
		at.Kept, at.KeptPart, at.KeptAfter = at.Kept+1, 0, ""
	}
	return false, nil
}

// keptPart writes the items as they are read, since together they may be
// larger than the memory, and no file for none. It returns the cursor of
// the last item of a part that is full, "" at the end.
func (x *writer) keptPart(id uuid.UUID, f KeptFile, at position) (after string, err error) {
	next, stop := iter.Pull2(f.Items(at.KeptAfter))
	defer stop()
	item, err, ok := next()
	if !ok || err != nil {
		return "", err
	}
	name := f.Name
	if item.Cursor != "" {
		name = fmt.Sprintf("%s-%05d.jsonl", strings.TrimSuffix(name, ".jsonl"), at.KeptPart)
	}
	err = x.entry(fmt.Sprintf("conversations/%s/%s", id, name), func(w io.Writer) error {
		size := 0
		for n := 1; ok; n++ {
			written, err := x.keptLine(w, item)
			if err != nil {
				return err
			}
			if size += written; item.Cursor != "" && (n >= EventsPerFile || size >= partBytes) {
				after = item.Cursor
				return nil
			}
			if item, err, ok = next(); err != nil {
				return err
			}
		}
		return nil
	})
	return after, err
}

// keptLine writes one item and returns its size.
func (x *writer) keptLine(w io.Writer, item module.HeldItem) (int, error) {
	line, err := json.Marshal(item.Value)
	if err != nil {
		return 0, err
	}
	if _, err := w.Write(append(line, '\n')); err != nil {
		return 0, err
	}
	return len(line), x.known(item.People)
}
