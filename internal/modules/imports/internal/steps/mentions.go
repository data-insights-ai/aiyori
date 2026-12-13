// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
)

// markdown is a post's text with Mattermost's mentions as Aiyori's: the
// @username of a person or bot the run brought (made, matched,
// deactivated or removed) becomes the account's token, @channel and @all
// <@channel>, @here <@here> (chat's parser, mentions.FromNames, reads
// them as Mattermost does: case aside, not in code, not in an address).
// Every other @name stays text and is reported as unresolvedMention with
// the name, never the text: it may be a feature Aiyori lacks, such as a
// user group. A text the tokens would make too long stays as written.
func (w *worker) markdown(ctx context.Context, text string) (string, error) {
	if !strings.Contains(text, "@") {
		return text, nil
	}
	var names []string
	mentions.FromNames(text, func(name string) (string, bool) {
		names = append(names, strings.ToLower(name))
		return "", false
	})
	if err := w.resolveNames(ctx, names); err != nil {
		return "", err
	}
	out, unresolved := mentions.FromNames(text, w.mentionToken)
	for _, name := range unresolved {
		w.problemNamed(imports.SkipUnresolvedMention, name)
	}
	if utf8.RuneCountInString(out) > chat.MaxMarkdown {
		return text, nil
	}
	return out, nil
}

// mentionToken is the token of a mentioned name, as chat writes it.
func (w *worker) mentionToken(name string) (string, bool) {
	switch n := strings.ToLower(name); n {
	case "channel", "all":
		return string(chat.BroadcastChannel), true
	case "here":
		return string(chat.BroadcastHere), true
	default:
		id, ok := w.people[n]
		return id.String(), ok
	}
}

// resolveNames looks up the people of mentioned names once a step: a
// name no person has is remembered, so a step asks for it once.
func (w *worker) resolveNames(ctx context.Context, names []string) error {
	var ask []string
	for _, n := range names {
		if _, ok := w.people[n]; !ok && !w.nobody[n] {
			ask = append(ask, n)
		}
	}
	if len(ask) == 0 {
		return nil
	}
	if err := w.resolve(ctx, ask); err != nil {
		return err
	}
	for _, n := range ask {
		if _, ok := w.people[n]; !ok {
			w.nobody[n] = true
		}
	}
	return nil
}
