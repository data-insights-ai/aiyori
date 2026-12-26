// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// What an update reads and writes of the parts' owners, beside what
// applying creates (fakes_test.go, contentfakes_test.go).

func (a *assistants) Managed(ctx context.Context, id uuid.UUID) (assistant.Assistant, error) {
	got, err := a.Assistant(ctx, id)
	if err == nil && got.OwnerID == nil && !caller(ctx).ActsAsAdmin() {
		return assistant.Assistant{}, assistant.ErrForbidden
	}
	return got, err
}

func (a *assistants) Update(ctx context.Context, id uuid.UUID, c assistant.Change) (assistant.Assistant, error) {
	if a.beforeUpdate != nil {
		a.beforeUpdate()
	}
	got, err := a.Managed(ctx, id)
	if err != nil {
		return got, err
	}
	if c.Version != got.Version {
		return assistant.Assistant{}, assistant.ErrConflict
	}
	got.DisplayName, got.Instructions, got.Version = *c.DisplayName, *c.Instructions, got.Version+1
	a.mu.Lock()
	defer a.mu.Unlock()
	a.all[id] = got
	return got, nil
}

func (s *skills) Contents(_ context.Context, id uuid.UUID) (assistant.SkillContents, error) {
	files, ok := s.files[id]
	if !ok {
		return assistant.SkillContents{}, assistant.ErrNotFound
	}
	return assistant.SkillContents{Files: files, Digest: digestOf(files), Approved: true}, nil
}

func (s *skills) Replace(ctx context.Context, id uuid.UUID, was string, files map[string][]byte) (string, error) {
	now, err := s.Contents(ctx, id)
	if err != nil {
		return "", err
	}
	if now.Digest != was {
		return "", assistant.ErrConflict
	}
	s.files[id] = files
	return digestOf(files), nil
}

// digestOf tells files apart by what their SKILL.md says.
func digestOf(files map[string][]byte) string { return "of " + string(files["SKILL.md"]) }

func (d *dataSets) Get(_ context.Context, id uuid.UUID) (datasets.View, error) {
	v, ok := d.all[id]
	if !ok {
		return datasets.View{}, datasets.ErrNotFound
	}
	return v, nil
}

func (d *dataSets) Update(ctx context.Context, id uuid.UUID, ch datasets.Change) (datasets.View, error) {
	v, err := d.Get(ctx, id)
	if err != nil {
		return v, err
	}
	if ch.Version != v.Version {
		return datasets.View{}, datasets.ErrConflict
	}
	v.Name, v.Version = *ch.Name, v.Version+1
	if ch.Columns != nil {
		v.Columns = ch.Columns
	}
	d.all[id] = v
	return v, nil
}

func (p *papers) SinceWritten(_ context.Context, id uuid.UUID, at time.Time) (documents.Since, error) {
	d, ok := p.all[id]
	if !ok {
		return documents.Since{}, documents.ErrNotFound
	}
	untouched := at.Equal(p.last(id)) && !slices.Contains(p.touched, id)
	// A document reads back otherwise than its Markdown was written.
	return documents.Since{Title: d.Title, Markdown: d.Markdown + "\n", UpdatedAt: p.last(id), Untouched: untouched}, nil
}

func (p *papers) CheckRewrite(context.Context, uuid.UUID, string, string) error { return p.refuses }

func (p *papers) Rewrite(_ context.Context, id uuid.UUID, at time.Time, title, markdown string) (documents.Document, error) {
	if p.beforeRewrite != nil {
		p.beforeRewrite()
	}
	if p.failsRewrite != nil && !p.failsLate {
		return documents.Document{}, p.failsRewrite
	}
	if !at.Equal(p.last(id)) {
		return documents.Document{}, documents.ErrChanged
	}
	was := p.all[id]
	d := was
	d.Title, d.Markdown = title, markdown
	p.all[id] = d
	if p.rewritten == nil {
		p.rewritten = map[uuid.UUID]time.Time{}
	}
	p.rewritten[id] = at.Add(time.Minute)
	if p.failsRewrite != nil { // its new title was put back, which is a change too
		d.Title, d.Markdown = was.Title, was.Markdown
		p.all[id] = d
		return documents.Document{ID: id, Title: d.Title, UpdatedAt: p.rewritten[id]}, p.failsRewrite
	}
	return documents.Document{ID: id, Title: title, UpdatedAt: p.rewritten[id]}, nil
}
