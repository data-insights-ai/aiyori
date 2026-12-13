// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// The names of Google's resources, as the migration checks them.
var (
	spaceName        = regexp.MustCompile(`^spaces/[A-Za-z0-9_-]{1,128}$`)
	subscriptionName = regexp.MustCompile(`^subscriptions/[A-Za-z0-9_.-]{1,255}$`)
	// TranscriptName is a transcript of a conference record.
	TranscriptName = regexp.MustCompile(`^(conferenceRecords/[A-Za-z0-9_-]{1,128})/transcripts/[A-Za-z0-9_-]{1,128}$`)
)

// maxTranscript is the most transcript text read, as Zoom's file at most
// (the answer limit of the egress client's Meetings): a longer one fails
// rather than being posted in part.
const maxTranscript = 4 << 20

// record is a conference record: one meeting held in a space.
type record struct {
	Space     string    `json:"space"`
	StartTime time.Time `json:"startTime"`
	EndTime   time.Time `json:"endTime"`
}

// transcript is a conference record's transcript.
type transcript struct {
	State     string    `json:"state"`
	StartTime time.Time `json:"startTime"`
	EndTime   time.Time `json:"endTime"`
}

// entry is a participant's words from a time on.
type entry struct {
	Participant string    `json:"participant"`
	Text        string    `json:"text"`
	StartTime   time.Time `json:"startTime"`
}

// participant is someone in a conference, by the kind of their account.
type participant struct {
	Name     string `json:"name"`
	Signedin *named `json:"signedinUser"`
	Anon     *named `json:"anonymousUser"`
	Phone    *named `json:"phoneUser"`
}

type named struct {
	DisplayName string `json:"displayName"`
}

// CallTranscript implements meetings.Follower: the transcript's
// conference record, checked to be of the call's space, then its entries
// with their speakers' names as WebVTT, which the module reads as it
// reads Zoom's. A transcript Meet still writes is ErrTranscriptPending,
// one Google does not have ErrNoTranscript.
func (c *Client) CallTranscript(ctx context.Context, as meetings.Actor, space, name string) (meetings.Transcript, error) {
	m := TranscriptName.FindStringSubmatch(name)
	if m == nil {
		return meetings.Transcript{}, meetings.Invalid("transcript", "a Meet transcript's name")
	}
	var rec record
	if err := c.read(ctx, as.Access, c.api+"/v2/"+m[1], &rec); err != nil {
		return meetings.Transcript{}, err
	}
	if rec.Space != space {
		return meetings.Transcript{}, meetings.ErrOtherMeeting
	}
	var t transcript
	if err := c.read(ctx, as.Access, c.api+"/v2/"+name, &t); err != nil {
		return meetings.Transcript{}, err
	}
	if t.State != "FILE_GENERATED" && t.State != "ENDED" {
		return meetings.Transcript{}, meetings.ErrTranscriptPending
	}
	names, err := c.participants(ctx, as.Access, m[1])
	if err != nil {
		return meetings.Transcript{}, err
	}
	vtt, err := c.entries(ctx, as.Access, name, t.StartTime, names)
	if err != nil {
		return meetings.Transcript{}, err
	}
	end := t.EndTime
	if end.IsZero() {
		end = rec.EndTime
	}
	return meetings.Transcript{Meeting: m[1], Instance: name, Start: t.StartTime, Minutes: int(end.Sub(t.StartTime).Round(time.Minute).Minutes()), VTT: vtt}, nil
}

// participants are the conference's participants' names, by their
// resource name.
func (c *Client) participants(ctx context.Context, access, rec string) (map[string]string, error) {
	names := map[string]string{}
	err := pages(ctx, c, access, c.api+"/v2/"+rec+"/participants?pageSize=250", func(page struct {
		Participants []participant `json:"participants"`
		Next         string        `json:"nextPageToken"`
	},
	) string {
		for _, p := range page.Participants {
			names[p.Name] = p.displayName()
		}
		return page.Next
	})
	return names, err
}

func (p participant) displayName() string {
	for _, n := range []*named{p.Signedin, p.Anon, p.Phone} {
		if n != nil && n.DisplayName != "" {
			return n.DisplayName
		}
	}
	return ""
}

// entries are the transcript's entries as WebVTT cues, timed from start;
// a transcript longer than maxTranscript fails.
func (c *Client) entries(ctx context.Context, access, name string, start time.Time, names map[string]string) ([]byte, error) {
	var b strings.Builder
	b.WriteString("WEBVTT\n")
	var over error
	err := pages(ctx, c, access, c.api+"/v2/"+name+"/entries?pageSize=100", func(page struct {
		Entries []entry `json:"transcriptEntries"`
		Next    string  `json:"nextPageToken"`
	},
	) string {
		for _, e := range page.Entries {
			writeCue(&b, e.StartTime.Sub(start), names[e.Participant], e.Text)
		}
		if b.Len() > maxTranscript {
			over = fmt.Errorf("%w: the transcript is longer than %d bytes", meetings.ErrNoTranscript, maxTranscript)
			return ""
		}
		return page.Next
	})
	if err = errors.Join(err, over); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// writeCue writes one entry as a cue "<at> --> <at>" and "Speaker: words"
// on one line: the speaker's name loses its colons and the words their
// line breaks, so each reads back as written.
func writeCue(b *strings.Builder, at time.Duration, speaker, words string) {
	// A cue's text never holds the timing arrow, which would start a new cue.
	words = strings.Join(strings.Fields(strings.ReplaceAll(words, "-->", "→")), " ")
	if words == "" {
		return
	}
	at = max(at, 0)
	stamp := fmt.Sprintf("%02d:%02d:%02d.000", int(at.Hours()), int(at.Minutes())%60, int(at.Seconds())%60)
	speaker = strings.Join(strings.Fields(strings.NewReplacer(":", " ", "-->", "→").Replace(speaker)), " ")
	fmt.Fprintf(b, "\n%s --> %s\n", stamp, stamp)
	if speaker != "" {
		b.WriteString(speaker + ": ")
	}
	b.WriteString(words + "\n")
}

// maxPages bounds a list's pages, so a token Google repeats ends.
const maxPages = 1000

// pages reads a list page by page into each, which returns the next
// page's token, empty at the end.
func pages[P any](ctx context.Context, c *Client, access, first string, each func(P) string) error {
	next := ""
	for range maxPages {
		target := first
		if next != "" {
			target += "&pageToken=" + url.QueryEscape(next)
		}
		var page P
		if err := c.read(ctx, access, target, &page); err != nil {
			return err
		}
		if next = each(page); next == "" {
			return nil
		}
	}
	return fmt.Errorf("%w: more than %d pages", meetings.ErrUnavailable, maxPages)
}

// read GETs a resource of the call; one Google does not have is no
// transcript.
func (c *Client) read(ctx context.Context, access, target string, out any) error {
	err := c.send(ctx, access, http.MethodGet, target, nil, out)
	if errors.Is(err, ErrGone) {
		return fmt.Errorf("%w: Google has no such resource", meetings.ErrNoTranscript)
	}
	return err
}

var _ meetings.Follower = (*Client)(nil)
