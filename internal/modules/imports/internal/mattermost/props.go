// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"unicode/utf8"
)

// Props are what the import reads of a post's props: the message
// attachments (Slack's format) that bots, plugins and webhooks post,
// often with no message of their own. Mattermost keeps props as any
// JSON, so they are read leniently (AttachmentsText): attachments that
// do not have their format add nothing, and never refuse the line.
type Props struct {
	Attachments jsontext.Value `json:"attachments"`
}

// messageAttachment is one Slack-style attachment of a post.
type messageAttachment struct {
	Pretext    string            `json:"pretext"`
	AuthorName string            `json:"author_name"`
	Title      string            `json:"title"`
	TitleLink  string            `json:"title_link"`
	Text       string            `json:"text"`
	Fields     []attachmentField `json:"fields"`
	Fallback   string            `json:"fallback"`
}

type attachmentField struct {
	Title string         `json:"title"`
	Value jsontext.Value `json:"value"`
}

// Text is the post's text as Aiyori keeps it: its message, then the
// text of its message attachments, at most MaxMessage characters.
func (r Reply) Text() string {
	parts := []string{r.Message}
	if a := r.Props.attachmentsText(); a != "" {
		parts = append(parts, a)
	}
	text := strings.TrimSpace(strings.Join(parts, "\n\n"))
	if utf8.RuneCountInString(text) > MaxMessage {
		text = string([]rune(text)[:MaxMessage])
	}
	return text
}

// attachmentsText writes the attachments as Markdown, as Mattermost
// shows them: pretext, author, the title (linked), the text and the
// fields; the fallback for one that has none of them.
func (p Props) attachmentsText() string {
	if len(p.Attachments) == 0 {
		return ""
	}
	var as []messageAttachment
	if json.Unmarshal(p.Attachments, &as) != nil {
		return ""
	}
	var out []string
	for _, a := range as {
		if s := a.markdown(); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n\n")
}

func (a messageAttachment) markdown() string {
	var lines []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			lines = append(lines, s)
		}
	}
	add(a.Pretext)
	add(a.AuthorName)
	add(a.title())
	add(a.Text)
	for _, f := range a.Fields {
		if v := fieldValue(f.Value); f.Title != "" || v != "" {
			add("**" + strings.TrimSpace(f.Title) + "**: " + v)
		}
	}
	if len(lines) == 0 {
		add(a.Fallback)
	}
	return strings.Join(lines, "\n")
}

// title is the attachment's title in bold, a link where it has a web
// address.
func (a messageAttachment) title() string {
	t := strings.TrimSpace(a.Title)
	if t == "" {
		return ""
	}
	link := strings.TrimSpace(a.TitleLink)
	if (strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "http://")) && !strings.ContainsAny(link, "<> \n") {
		return "**[" + t + "](<" + link + ">)**"
	}
	return "**" + t + "**"
}

// fieldValue is a field's value as text: Mattermost takes a string or
// a number.
func fieldValue(v jsontext.Value) string {
	switch v.Kind() {
	case '"':
		var s string
		if json.Unmarshal(v, &s) == nil {
			return strings.TrimSpace(s)
		}
	case '0', 't', 'f':
		return string(v)
	}
	return ""
}
