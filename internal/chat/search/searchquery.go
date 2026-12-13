// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Bounds of a search, as in the API.
const (
	maxSearchQuery = 500 // characters of q
	maxSearchWords = 16
	// in: and from: filters together; each name of a person costs a
	// match over the accounts, each channel a term of the query.
	maxSearchFilters = 16
)

// SearchQuery is a parsed search: the words every hit contains, each as
// a prefix of a word of its text, and the filters. Several in: or from:
// filters widen each other; the rest narrow.
type SearchQuery struct {
	// Words are matched as prefixes, after folding case and accents; a
	// quoted one is a phrase.
	Words []string
	// ChannelIDs and ChannelNames come from in:; a hit is in one of them.
	ChannelIDs   []uuid.UUID
	ChannelNames []string
	// AuthorIDs, AuthorNames and FromMe come from from:; the service
	// turns names into ids (Names).
	AuthorIDs   []uuid.UUID
	AuthorNames []string
	FromMe      bool
	// Since and Until bound the time of posting, Until exclusive; zero is open.
	Since, Until time.Time
	HasFile      bool
	InThread     bool
}

func (q SearchQuery) fromSomeone() bool {
	return len(q.AuthorIDs) > 0 || len(q.AuthorNames) > 0 || q.FromMe
}

func (q SearchQuery) filtered() bool {
	return len(q.ChannelIDs) > 0 || len(q.ChannelNames) > 0 || q.fromSomeone() ||
		!q.Since.IsZero() || !q.Until.IsZero() || q.HasFile || q.InThread
}

const day = 24 * time.Hour

// ParseSearch reads a search as people and agents write it: words, quoted
// phrases and the filters in:#channel, from:@person (a name, "me" or an
// id), before:, after: and on: with a day as YYYY-MM-DD in UTC (before
// and after leave that day out, as in Slack), has:file and is:thread.
// Anything else with a colon is a word.
func ParseSearch(raw string) (SearchQuery, error) {
	if utf8.RuneCountInString(raw) > maxSearchQuery || !chat.PlainText(raw) {
		return SearchQuery{}, fmt.Errorf("%w: q: at most %d characters", chat.ErrInvalidInput, maxSearchQuery)
	}
	var q SearchQuery
	for _, term := range searchTerms(raw) {
		key, value, ok := strings.Cut(term, ":")
		handled := false
		if ok && value != "" {
			var err error
			if handled, err = q.filter(strings.ToLower(key), value); err != nil {
				return SearchQuery{}, err
			}
		}
		if !handled && strings.IndexFunc(term, letterOrDigit) >= 0 {
			q.Words = append(q.Words, term)
		}
	}
	if len(q.Words) > maxSearchWords {
		return SearchQuery{}, fmt.Errorf("%w: q: at most %d words", chat.ErrInvalidInput, maxSearchWords)
	}
	if len(q.ChannelIDs)+len(q.ChannelNames)+len(q.AuthorIDs)+len(q.AuthorNames) > maxSearchFilters {
		return SearchQuery{}, fmt.Errorf("%w: q: at most %d in: and from: filters", chat.ErrInvalidInput, maxSearchFilters)
	}
	if len(q.Words) == 0 && !q.filtered() {
		return SearchQuery{}, fmt.Errorf("%w: q: a word or a filter", chat.ErrInvalidInput)
	}
	return q, nil
}

// filter applies one key:value term; false when key is no filter.
func (q *SearchQuery) filter(key, value string) (bool, error) {
	switch key {
	case "in":
		name := strings.ToLower(strings.TrimPrefix(value, "#"))
		if id, err := uuid.Parse(name); err == nil {
			q.ChannelIDs = append(q.ChannelIDs, id)
		} else {
			q.ChannelNames = append(q.ChannelNames, name)
		}
	case "from":
		name := strings.TrimPrefix(value, "@")
		if id, err := uuid.Parse(name); err == nil {
			q.AuthorIDs = append(q.AuthorIDs, id)
		} else if strings.EqualFold(name, "me") {
			q.FromMe = true
		} else {
			q.AuthorNames = append(q.AuthorNames, name)
		}
	case "before", "after", "on":
		return true, q.dates(key, value)
	case "has":
		if !strings.EqualFold(value, "file") {
			return false, fmt.Errorf("%w: q: has: takes only has:file", chat.ErrInvalidInput)
		}
		q.HasFile = true
	case "is":
		if !strings.EqualFold(value, "thread") {
			return false, fmt.Errorf("%w: q: is: takes only is:thread", chat.ErrInvalidInput)
		}
		q.InThread = true
	default:
		return false, nil
	}
	return true, nil
}

func (q *SearchQuery) dates(key, value string) error {
	d, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return fmt.Errorf("%w: q: %s: a day as YYYY-MM-DD", chat.ErrInvalidInput, key)
	}
	since, until := d, d.Add(day)
	switch key {
	case "after":
		since, until = d.Add(day), time.Time{}
	case "before":
		since, until = time.Time{}, d
	}
	if !since.IsZero() && since.After(q.Since) {
		q.Since = since
	}
	if !until.IsZero() && (q.Until.IsZero() || until.Before(q.Until)) {
		q.Until = until
	}
	return nil
}

// searchTerms splits at white space outside double quotes and drops the
// quotes, so from:"Ada Lovelace" and "release plan" are one term each.
func searchTerms(raw string) []string {
	var terms []string
	var b strings.Builder
	quoted := false
	for _, r := range raw {
		switch {
		case r == '"':
			quoted = !quoted
		case unicode.IsSpace(r) && !quoted:
			if b.Len() > 0 {
				terms = append(terms, b.String())
				b.Reset()
			}
		default:
			b.WriteRune(r)
		}
	}
	if b.Len() > 0 {
		terms = append(terms, b.String())
	}
	return terms
}

func letterOrDigit(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
