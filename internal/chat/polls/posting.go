// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// maxLabel is the longest label of a form's field (the catalog's).
const maxLabel = 80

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
	switch p.Votes {
	case "":
		p.Votes = chat.VotesChangeable
	case chat.VotesChangeable, chat.VotesFinal:
	default:
		return fmt.Errorf("%w: poll.votes: changeable or final", chat.ErrInvalidInput)
	}
	switch p.Ballot {
	case "":
		p.Ballot = chat.BallotOpen
	case chat.BallotOpen, chat.BallotAnonymous:
	default:
		return fmt.Errorf("%w: poll.ballot: open or anonymous", chat.ErrInvalidInput)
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
	if utf8.RuneCountInString(label) > maxLabel {
		label = string([]rune(label)[:maxLabel-1]) + "…"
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
