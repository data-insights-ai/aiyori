// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// emoji keeps a custom emoji of the archive under its name, with the
// checks of an upload; a name the workspace has keeps its emoji. An
// image the emoji module refuses (not square, too large, not PNG, GIF or WebP)
// and one beyond the workspace's cap are reported, and reactions with it
// then show its name.
func (w *worker) emoji(ctx context.Context, e mattermost.Emoji) error {
	name, _ := mattermost.DataPath(e.Image) // Decode checked it
	f, ok := w.arc.File(name)
	switch {
	case !ok:
		w.problem(imports.SkipMissingFile)
		return nil
	case f.UncompressedSize64 > emoji.MaxSize:
		w.problem(imports.SkipFileTooLarge)
		return nil
	}
	image, err := readAll(f.Open, emoji.MaxSize)
	if mattermost.Corrupt(err) {
		w.problem(imports.SkipMissingFile)
		return nil
	}
	if err != nil {
		return err
	}
	created, err := w.s.p.Emoji.Import(ctx, emoji.Imported{Name: e.Name, ContentType: w.s.p.Detect(image), Image: image, CreatedBy: w.by()})
	switch {
	case errors.Is(err, chat.ErrInvalidInput), errors.Is(err, chat.ErrTooLarge), errors.Is(err, emoji.ErrFull):
		w.problem(imports.SkipInvalid)
	case err != nil:
		return err
	case created:
		w.counts.Emoji++
	}
	return nil
}

// emojiNamed is a reaction's emoji as chat stores it: a standard one by
// its short code or Unicode name, else a custom one as ":name:", whether
// the archive holds it or not (Mattermost keeps the reactions of a custom
// emoji it deleted): like one whose image was refused, it shows its
// name. False for a name no custom emoji may have.
func (w *worker) emojiNamed(name string) (string, bool) {
	if e, ok := reactions.EmojiNamed(name); ok {
		return e, true
	}
	if name = strings.ToLower(name); reactions.CustomEmojiName(name) {
		return ":" + name + ":", true
	}
	return "", false
}

// readAll reads a file of the archive whose size was checked.
func readAll(open func() (io.ReadCloser, error), limit int64) ([]byte, error) {
	r, err := open()
	if err != nil {
		return nil, fmt.Errorf("open a file of the archive: %w", err)
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read a file of the archive: %w", err)
	}
	return data, nil
}
