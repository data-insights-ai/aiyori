// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mymail

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// ErrNoModify: none of the person's accounts lets Aiyori change their
// mails' labels.
var ErrNoModify = fmt.Errorf("%w: connect your Google account with organizing your mail under Settings → Connectors first", google.ErrConflict)

// maxLabels bounds the labels one change adds or removes.
const maxLabels = 10

// systemLabels are Gmail's own labels a person adds or removes: archiving
// removes INBOX, reading UNREAD. Trash, spam, sent and drafts are never
// changed, so nothing is deleted or moved out of sight.
var systemLabels = []string{"INBOX", "UNREAD", "STARRED", "IMPORTANT"}

// LabelChange changes the labels of one of a person's mails (MailID) or of
// every mail of a thread (ThreadID), by the labels' names.
type LabelChange struct {
	Account     string
	MailID      string
	ThreadID    string
	Add, Remove []string
}

// Labeled is where a change was made.
type Labeled struct {
	Account string
	Link    string
}

// Modify adds and removes labels with the writer's own grant, audited by
// the mail and the labels' count, never their names.
func (s *Service) Modify(ctx context.Context, w google.Writer, in LabelChange) (Labeled, error) {
	if err := s.CheckPerson(ctx, w); err != nil {
		return Labeled{}, err
	}
	thread := in.ThreadID != ""
	id := in.ThreadID
	if !thread {
		id = google.MailIDOf(in.MailID)
	}
	switch {
	case (in.MailID == "") == (in.ThreadID == ""):
		return Labeled{}, google.Invalid("mailId and threadId", "one of them")
	case len(in.Add)+len(in.Remove) == 0 || len(in.Add) > maxLabels || len(in.Remove) > maxLabels:
		return Labeled{}, google.Invalid("add and remove", fmt.Sprintf("1 to %d labels each, at least one in all", maxLabels))
	}
	if err := checkID("mailId", id); err != nil {
		return Labeled{}, err
	}
	g := s.Gmail
	if g == nil {
		return Labeled{}, ErrNoModify
	}
	r, ok, err := s.conns.ReachFor(ctx, w.PersonID, google.AccessPersonalMailModify, in.Account)
	if err != nil {
		return Labeled{}, err
	}
	if !ok {
		return Labeled{}, ErrNoModify
	}
	labels, err := g.MailLabels(ctx, r.Access, r.Account)
	if err != nil {
		return Labeled{}, refused(err)
	}
	add, err := labelIDs(labels, in.Add)
	if err != nil {
		return Labeled{}, err
	}
	remove, err := labelIDs(labels, in.Remove)
	if err != nil {
		return Labeled{}, err
	}
	if err := g.ModifyMail(ctx, r.Access, r.Account, id, thread, add, remove); err != nil {
		return Labeled{}, refused(err)
	}
	s.RecordWrite(ctx, w, audit.MyMailLabelsChanged, "users/"+w.PersonID.String(), r.Account, map[string]string{
		"mailId": in.MailID, "threadId": in.ThreadID, "added": strconv.Itoa(len(add)), "removed": strconv.Itoa(len(remove)),
	})
	return Labeled{Account: r.Account, Link: link(r.Account, id)}, nil
}

// labelIDs are the ids of the labels names names: one of Gmail's own a
// person changes, or one of their own, matched without case.
func labelIDs(labels []google.MailLabel, names []string) ([]string, error) {
	out := make([]string, 0, len(names))
	for _, n := range names {
		n = strings.TrimSpace(n)
		i := slices.IndexFunc(labels, func(l google.MailLabel) bool {
			if l.Kind == "system" {
				return slices.Contains(systemLabels, l.ID) && strings.EqualFold(l.ID, n)
			}
			return strings.EqualFold(l.Name, n)
		})
		if i < 0 {
			return nil, google.Invalid("labels", strings.Join(systemLabels, ", ")+" or one of the mailbox's own labels; "+strconv.Quote(n)+" is none")
		}
		out = append(out, labels[i].ID)
	}
	return out, nil
}
