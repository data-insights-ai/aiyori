// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxOption is the longest option of a poll, and of the form's label
// derived from its question: the catalog's longest label.
const MaxOption = 80

// Prepare checks the poll a message is posted with against its rules
// and the workspace's (how many options, who creates polls), fills in its
// defaults and sets the message's form, derived from it: before the
// post's transaction, which stores both (forms.AttachParts, Attach).
func Prepare(ctx context.Context, k chat.Kernel, in *chat.NewMessage) error {
	p := in.Poll
	if p == nil {
		return nil
	}
	if in.Interaction != nil {
		return fmt.Errorf("%w: poll: not with interaction", chat.ErrInvalidInput)
	}
	question := strings.TrimSpace(in.Markdown)
	if question == "" {
		return fmt.Errorf("%w: markdown: a poll's question", chat.ErrInvalidInput)
	}
	rules, err := k.Rules(ctx)
	if err != nil {
		return err
	}
	// Checked for whom the post is for: a workflow's owner (chat.PollsFor).
	if err := chat.MayCreatePolls(ctx, rules); err != nil {
		return err
	}
	if err := checkPoll(p, k, optionLimit(rules)); err != nil {
		return err
	}
	ui := form(question, *p)
	if ui.Check() != nil {
		// The question's first line makes no label (a format character):
		// the form is named by its options, in no one language, whose
		// labels passed the check; the message shows the question.
		ui = form(strings.Join(p.Options, " / "), *p)
	}
	if err := ui.Check(); err != nil {
		return err
	}
	in.Interaction = &chat.NewInteraction{UI: ui, PerPerson: true}
	return nil
}

// MayCreate says whether the caller in ctx may create polls, as Prepare
// holds a poll to it (chat.MayCreatePolls): a slash command lists /poll
// only then.
func (s *Service) MayCreate(ctx context.Context) (bool, error) {
	rules, err := s.k.Rules(ctx)
	if err != nil {
		return false, err
	}
	err = chat.MayCreatePolls(ctx, rules)
	if errors.Is(err, chat.ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// optionLimit is the workspace's most options per poll, the ceiling
// when it sets none or more.
func optionLimit(w identity.Workspace) int {
	if w.PollOptions < 2 || w.PollOptions > identity.MaxPollOptions {
		return identity.MaxPollOptions
	}
	return w.PollOptions
}

// checkPoll holds p to its rules and sets its defaults.
func checkPoll(p *chat.NewPoll, k chat.Kernel, most int) error {
	if err := checkOptions(p, most); err != nil {
		return err
	}
	if err := checkModes(p); err != nil {
		return err
	}
	return checkTimes(p, k.Now())
}

// checkOptions trims the options and holds them to 2 to most, each once.
func checkOptions(p *chat.NewPoll, most int) error {
	if len(p.Options) < 2 || len(p.Options) > most {
		return fmt.Errorf("%w: poll.options: 2 to %d", chat.ErrInvalidInput, most)
	}
	seen := map[string]bool{}
	for i, o := range p.Options {
		o = strings.TrimSpace(o)
		if o == "" || seen[o] {
			return fmt.Errorf("%w: poll.options: each one once, not blank", chat.ErrInvalidInput)
		}
		seen[o], p.Options[i] = true, o
	}
	return nil
}

// checkModes sets the modes' defaults and refuses others.
func checkModes(p *chat.NewPoll) error {
	if p.RecordsDecision == nil {
		p.RecordsDecision = new(true)
	}
	p.Votes, p.Ballot = cmp.Or(p.Votes, chat.VotesChangeable), cmp.Or(p.Ballot, chat.BallotOpen)
	if !slices.Contains(Votes, p.Votes) {
		return fmt.Errorf("%w: poll.votes: one of %s", chat.ErrInvalidInput, joined(Votes))
	}
	if !slices.Contains(Ballots, p.Ballot) {
		return fmt.Errorf("%w: poll.ballot: one of %s", chat.ErrInvalidInput, joined(Ballots))
	}
	return nil
}

// checkTimes holds closing and reminding to the future, the reminder
// before the closing.
func checkTimes(p *chat.NewPoll, now time.Time) error {
	switch {
	case p.ClosesAt != nil && !p.ClosesAt.After(now):
		return fmt.Errorf("%w: poll.closesAt: in the future", chat.ErrInvalidInput)
	case p.RemindAt != nil && !p.RemindAt.After(now):
		return fmt.Errorf("%w: poll.remindAt: in the future", chat.ErrInvalidInput)
	case p.RemindAt != nil && p.ClosesAt != nil && !p.RemindAt.Before(*p.ClosesAt):
		return fmt.Errorf("%w: poll.remindAt: before closesAt", chat.ErrInvalidInput)
	}
	return nil
}

// form is the poll's form: a choice of its options named by the
// question's first line, and a button that votes.
func form(question string, p chat.NewPoll) rich.UI {
	label, _, _ := strings.Cut(question, "\n")
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > MaxOption {
		label = string([]rune(label)[:MaxOption-1]) + "…"
	}
	return formNamed(label, p)
}

// formNamed is the poll's form with its choice named label. An option's
// value is its position from 1.
func formNamed(label string, p chat.NewPoll) rich.UI {
	options := make([]rich.ChoiceOption, len(p.Options))
	for i, o := range p.Options {
		options[i] = rich.ChoiceOption{Value: strconv.Itoa(i + 1), Label: o}
	}
	return rich.UI{Components: []rich.Component{
		{ID: "root", Component: rich.ComponentColumn, Children: []string{chat.PollField, chat.PollAction}},
		{ID: chat.PollField, Component: rich.ComponentChoicePicker, Label: label, Name: chat.PollField, Options: options, Multiple: p.Multiple, Required: true},
		{ID: chat.PollAction, Component: rich.ComponentButton, Label: "Vote", Action: chat.PollAction, Variant: "primary"},
	}}
}

// Of is the poll a message m is posted with, as Prepare checked it.
func Of(m chat.Message, p chat.NewPoll) chat.Poll {
	return chat.Poll{
		MessageID: m.ID, Multiple: p.Multiple, Votes: p.Votes, Ballot: p.Ballot,
		ClosesAt: p.ClosesAt, RemindAt: p.RemindAt, RecordsDecision: p.RecordsDecision == nil || *p.RecordsDecision,
	}
}

// Posted adds the poll a message was just posted with to the view of its
// form: no votes yet.
func Posted(m chat.Message, in chat.NewMessage, v *chat.InteractionView) *chat.InteractionView {
	if in.Poll == nil || v == nil {
		return v
	}
	if p := Of(m, *in.Poll); p.Anonymous() {
		v.Poll = chat.AnonymousPollViewOf(p, v.Interaction, chat.Tally{})
	} else {
		v.Poll = chat.PollViewOf(p, v.Interaction, nil, chat.AnswerSummary{})
	}
	return v
}

// Attach stores the poll of a message in its post's transaction, after
// its form (forms.AttachParts).
func Attach(ctx context.Context, tx chat.Store, m chat.Message, in chat.NewMessage) error {
	if in.Poll == nil {
		return nil
	}
	return tx.InsertPoll(ctx, Of(m, *in.Poll))
}
