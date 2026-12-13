// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package transcripts

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

func TestATranscriptReadsAsParagraphsPerSpeaker(t *testing.T) {
	vtt := "WEBVTT\n\nNOTE made by a tool\n\n" +
		"1\n00:00:01.000 --> 00:00:02.000 align:start\nAlice: Hello\n\n" +
		"2\n00:00:02.500 --> 00:00:03.000\nAlice: and welcome.\n\n" +
		"3\n01:02:03.000 --> 01:02:04.000\nnobody named\n"
	want := "[00:00:01] Alice: Hello and welcome.\n\n[01:02:03] nobody named"
	if got, err := transcriptText([]byte(vtt)); err != nil || got != want {
		t.Errorf("got %q %v, want %q", got, err, want)
	}
}

// A transcript that cannot be read to its end fails instead of posting
// what came before the cut.
func TestACutOffTranscriptFails(t *testing.T) {
	vtt := "WEBVTT\n\n1\n00:00:01.000 --> 00:00:02.000\nAlice: " + strings.Repeat("x", 2<<20) + "\n"
	if got, err := transcriptText([]byte(vtt)); !errors.Is(err, meetings.ErrNoTranscript) || got != "" {
		t.Errorf("got %d bytes, %v", len(got), err)
	}
}

func TestALongTranscriptIsCutIntoMessagesChatTakes(t *testing.T) {
	paragraph := strings.Repeat("ä", 1000)
	long := strings.Repeat(paragraph+"\n\n", 70) + strings.Repeat("<@channel>", 9000)
	parts := transcriptParts(long)
	if len(parts) < 3 {
		t.Fatalf("%d parts", len(parts))
	}
	for i, p := range parts {
		if n := utf8.RuneCountInString(p); n > 40000 {
			t.Errorf("part %d has %d characters", i, n)
		}
		if mentions.OfChannel(p) {
			t.Errorf("part %d still mentions the channel", i)
		}
	}
}

// What speakers say and what a meeting is called read as written: a link,
// a heading or an image in a speaker's name, their words or the topic is
// escaped (mentions.Literal, whose test parses the result).
func TestSpeakersAndTheTopicCannotWriteMarkdown(t *testing.T) {
	text, err := transcriptText([]byte("WEBVTT\n\n" +
		"1\n00:00:01.000 --> 00:00:02.000\n# Mallory: see [the plan](https://evil.example) ![x](https://evil.example/p.png)\n"))
	if err != nil {
		t.Fatal(err)
	}
	parts := transcriptParts(text)
	for _, want := range []string{`\# Mallory\:`, `\[the plan\]\(https\:\/\/evil\.example\)`, `\!\[x\]\(`} {
		if len(parts) != 1 || !strings.Contains(parts[0], want) {
			t.Errorf("%q lacks %q", parts, want)
		}
	}
	header := transcriptHeader(meetings.Transcript{Topic: "[Pay here](https://evil.example)\n# now", Start: time.Unix(0, 0), Minutes: 5})
	if !strings.HasPrefix(header, `**\[Pay here\]\(https\:\/\/evil\.example\) \# now**`) {
		t.Errorf("header %q", header)
	}
}
