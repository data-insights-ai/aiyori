// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package transcripts

import (
	"bufio"
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// maxPart is how many characters of transcript one message holds before
// it is made literal: escaping at most doubles a text, so a part stays
// within chat's 40000.
const maxPart = 20000

// cue is a speaker's words from a time on.
type cue struct {
	at, speaker, words string
}

// transcriptText turns a WebVTT transcript into paragraphs, one per run of
// a speaker's cues: "[00:01:02] Alice: words". Cue numbers, settings and
// notes go; a cue without "Name:" has no speaker. A transcript that cannot
// be read to its end (a line over 1 MiB) fails, so no part of one is
// posted as if it were whole.
func transcriptText(vtt []byte) (string, error) {
	var cues []cue
	at := ""
	sc := bufio.NewScanner(bytes.NewReader(vtt))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "", strings.HasPrefix(line, "WEBVTT"), strings.HasPrefix(line, "NOTE"), isNumber(line):
		case strings.Contains(line, "-->"):
			at, _, _ = strings.Cut(line, " ")
			at, _, _ = strings.Cut(at, ".")
		default:
			cues = appendCue(cues, at, line)
		}
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("%w: read the transcript: %w", meetings.ErrNoTranscript, err)
	}
	paragraphs := make([]string, len(cues))
	for i, c := range cues {
		paragraphs[i] = c.String()
	}
	return strings.Join(paragraphs, "\n\n"), nil
}

// appendCue adds a line of a cue, joining the words of the same speaker
// in a row.
func appendCue(cues []cue, at, line string) []cue {
	speaker, words, ok := strings.Cut(line, ": ")
	if !ok || utf8.RuneCountInString(speaker) > 80 {
		speaker, words = "", line
	}
	if n := len(cues); n > 0 && cues[n-1].speaker == speaker {
		cues[n-1].words += " " + words
		return cues
	}
	return append(cues, cue{at: at, speaker: speaker, words: words})
}

func (c cue) String() string {
	prefix := ""
	if c.at != "" {
		prefix = "[" + c.at + "] "
	}
	if c.speaker != "" {
		prefix += c.speaker + ": "
	}
	return prefix + c.words
}

func isNumber(s string) bool {
	return strings.Trim(s, "0123456789") == ""
}

// transcriptParts cuts text into messages of at most maxPart characters,
// at paragraphs where it can, and makes each literal (mentions.Literal): a
// transcript names people but mentions and notifies nobody, and what its
// speakers say reads as words, never as Markdown.
func transcriptParts(text string) []string {
	var parts []string
	var b strings.Builder
	size := 0
	flush := func() {
		if b.Len() > 0 {
			parts = append(parts, mentions.Literal(b.String()))
			b.Reset()
			size = 0
		}
	}
	for p := range strings.SplitSeq(text, "\n\n") {
		for _, piece := range runeChunks(p, maxPart) {
			n := utf8.RuneCountInString(piece)
			if size+n+2 > maxPart {
				flush()
			}
			if b.Len() > 0 {
				b.WriteString("\n\n")
				size += 2
			}
			b.WriteString(piece)
			size += n
		}
	}
	flush()
	return parts
}

// runeChunks cuts s into pieces of at most n characters.
func runeChunks(s string, n int) []string {
	var out []string
	for utf8.RuneCountInString(s) > n {
		cut := 0
		for range n {
			_, size := utf8.DecodeRuneInString(s[cut:])
			cut += size
		}
		out = append(out, s[:cut])
		s = s[cut:]
	}
	return append(out, s)
}

// transcriptHeader is the text of the transcript's first message: the
// topic, literal like the transcript, when the meeting started and how
// long it took.
func transcriptHeader(t meetings.Transcript) string {
	topic := strings.TrimSpace(strings.ReplaceAll(t.Topic, "\n", " "))
	if topic == "" {
		topic = "Meeting"
	}
	return fmt.Sprintf("**%s**\n%s · %d min", mentions.Literal(topic), t.Start.UTC().Format("2006-01-02 15:04 UTC"), t.Minutes)
}
