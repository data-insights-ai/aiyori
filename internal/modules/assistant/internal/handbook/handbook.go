// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package handbook answers questions about Aiyori from its handbook, the
// English pages the web image serves at /docs/ (searchHandbook, the
// assistants' search_handbook): by words, the administration pages only
// for a caller who acts as admin. The pages come in as a file system, the
// binary's embedded copy in production.
package handbook

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Query is a question to the handbook, in English words; Limit 0 for
// DefaultLimit.
type Query struct {
	Q     string
	Limit int
}

// Section is a part of a page that answers a query: the page's title, the
// section's heading (empty for the page's introduction), its path on the
// website and its Markdown.
type Section struct {
	Page    string
	Heading string
	Link    string
	Text    string
}

// Result is the sections that answer a query, best first.
type Result struct {
	Sections []Section
}

// The bounds of a query.
const (
	DefaultLimit = 3
	MaxLimit     = 5
	MaxQuery     = 500
	// maxSectionRunes cuts a long section, so a result stays a few
	// thousand tokens.
	maxSectionRunes = 4000
)

// Service searches the handbook.
type Service struct {
	sections []section
}

// NewService reads the handbook in pages once.
func NewService(pages fs.FS) (*Service, error) {
	sections, err := load(pages)
	if err != nil {
		return nil, err
	}
	return &Service{sections: sections}, nil
}

// Search finds the sections that answer q for the caller in ctx. The
// administration pages are searched only when the caller acts as admin
// (for an API key, with the assistant area's admin scope): they are of no
// use to anyone else, and an assistant should not walk a member through
// pages that are not theirs.
func (s *Service) Search(ctx context.Context, q Query) (Result, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Result{}, err
	}
	q.Q = strings.TrimSpace(q.Q)
	limit := cmp.Or(q.Limit, DefaultLimit)
	if q.Q == "" || utf8.RuneCountInString(q.Q) > MaxQuery || limit < 1 || limit > MaxLimit {
		return Result{}, fmt.Errorf("%w: a question of 1 to %d characters and a limit of 1 to %d", assistant.ErrInvalidInput, MaxQuery, MaxLimit)
	}
	admin := p.ActsAsAdmin()
	readable := make([]section, 0, len(s.sections))
	for _, sec := range s.sections {
		if admin || !sec.admin {
			readable = append(readable, sec)
		}
	}
	out := Result{Sections: []Section{}}
	for _, sec := range ranked(readable, q.Q, limit) {
		out.Sections = append(out.Sections, Section{Page: sec.page, Heading: sec.heading, Link: sec.link, Text: cut(sec.text)})
	}
	return out, nil
}

func cut(text string) string {
	if r := []rune(text); len(r) > maxSectionRunes {
		return string(r[:maxSectionRunes]) + " …"
	}
	return text
}
