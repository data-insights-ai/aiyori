// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// The fakes of a data set's and a document's owners. What they refuse of a
// name or a text is their modules' own test.

type dataSets struct {
	all     map[uuid.UUID]datasets.View
	refuses error
}

func (d *dataSets) Check(context.Context, uuid.UUID, datasets.New) error { return d.refuses }

func (d *dataSets) Create(_ context.Context, channel uuid.UUID, in datasets.New) (datasets.View, error) {
	v := datasets.View{ID: uuid.NewV7(), ChannelID: channel, Name: in.Name, Columns: in.Columns, Key: in.Key, Settings: in.Settings, Version: 1}
	v.Manages = true
	d.all[v.ID] = v
	return v, nil
}

func (d *dataSets) DeleteUnused(ctx context.Context, id uuid.UUID) (bool, error) {
	if v, ok := d.all[id]; ok && (v.Rows > 0 || len(v.Fillers) > 0) {
		return false, nil
	}
	err := d.Delete(ctx, id)
	return err == nil, err
}

func (d *dataSets) Delete(ctx context.Context, id uuid.UUID) error {
	if _, ok := d.all[id]; !ok || ctx.Err() != nil {
		return datasets.ErrNotFound
	}
	delete(d.all, id)
	return nil
}

// papers are documents; section is the text of the channel's document's
// only section, touched the documents people changed.
type papers struct {
	all     map[uuid.UUID]documents.NewDocument
	section string
	refuses error
	channel uuid.UUID
	touched []uuid.UUID
	// rewritten is when Rewrite wrote a document last.
	rewritten map[uuid.UUID]time.Time
	fails     error
	// failsRewrite fails Rewrite, with failsLate once it changed the title.
	failsRewrite error
	failsLate    bool
	// beforeRewrite runs in Rewrite, the last part's of an update.
	beforeRewrite func()
	// late fails FillSection once its text is written.
	late error
}

var written = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

func (p *papers) CheckDocument(context.Context, documents.NewDocument) error { return p.refuses }

func (p *papers) CreateDocument(_ context.Context, in documents.NewDocument) (documents.Text, documents.Edited, error) {
	p.all[in.ID] = in
	if p.fails != nil {
		return documents.Text{}, documents.Edited{}, p.fails
	}
	return documents.Text{ID: in.ID, UpdatedAt: written}, documents.Edited{InEffect: true}, nil
}

func (p *papers) Delete(ctx context.Context, id uuid.UUID) error {
	if _, ok := p.all[id]; !ok || ctx.Err() != nil {
		return documents.ErrNotFound
	}
	delete(p.all, id)
	return nil
}

func (p *papers) DeleteUntouched(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	if slices.Contains(p.touched, id) || !at.Equal(p.last(id)) {
		return false, nil
	}
	return true, p.Delete(ctx, id)
}

// last is when id was written last by a template.
func (p *papers) last(id uuid.UUID) time.Time {
	if at, ok := p.rewritten[id]; ok {
		return at
	}
	return written
}

func (p *papers) CheckSection(context.Context, uuid.UUID, documents.Section, string) (bool, error) {
	return p.section == "", nil
}

func (p *papers) FillSection(_ context.Context, _ uuid.UUID, _ documents.Section, markdown string) (documents.Filled, error) {
	out := documents.Filled{Document: documents.Document{ID: p.channel}}
	if p.section == "" {
		p.section, out.Blocks = markdown, []string{"2:abc"}
	}
	return out, p.late
}

func (p *papers) Edit(_ context.Context, in documents.NewEdit) (documents.Edited, error) {
	if len(in.Edits) == 1 && in.Edits[0].Markdown == "" {
		p.section = ""
	}
	return documents.Edited{InEffect: true}, nil
}

func (c *chats) OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error) {
	id := uuid.NewV7()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.members[id] = map[uuid.UUID]chat.Role{caller(ctx).UserID: chat.RoleMember, others[0]: chat.RoleMember}
	c.direct = id
	c.directs = append(c.directs, id)
	return chat.ChannelView{ID: id, Kind: chat.KindDirect}, nil
}

func (c *chats) FindDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error) {
	for _, id := range c.directs {
		_, mine := c.role(id, caller(ctx).UserID)
		if _, theirs := c.role(id, others[0]); mine && theirs {
			return chat.ChannelView{ID: id, Kind: chat.KindDirect}, nil
		}
	}
	return chat.ChannelView{}, chat.ErrNotFound
}
