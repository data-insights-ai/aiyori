// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package auditing

import (
	"context"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// knownRun is the api's grant of one run, and of a woken run of the same
// assistant and conversation.
type knownRun struct {
	id, woken uuid.UUID
	asked     audit.AskedRun
}

func (k knownRun) RunOf(_ context.Context, id uuid.UUID) (audit.AskedRun, error) {
	switch id {
	case k.id:
		return k.asked, nil
	case k.woken:
		w := k.asked
		w.Woken, w.WokenFrom = true, k.id
		return w, nil
	}
	return audit.AskedRun{}, audit.ErrNoRun
}

// Who asked an assistant's run is the api's grant of the run, never the
// work role's word, and only for an entry of that run in its time: a
// forged requestedBy is replaced by the run's asker; an entry of another
// target, of another action or too late names nobody; a run without a
// grant names nobody and keeps the run it named as unverified, a woken
// run (whose task the work role wrote) names nobody but the run that set
// it, and a person named as the actor is cleared.
func TestTheAPINamesWhoAskedFromItsGrants(t *testing.T) {
	now := time.Now()
	run := knownRun{id: uuid.NewV7(), woken: uuid.NewV7(), asked: audit.AskedRun{Asker: uuid.NewV7(), Assistant: uuid.NewV7(), Channel: uuid.NewV7(), Until: now}}
	audits := audit.NewRecorder(nil, audit.Settings{}, slog.New(slog.DiscardHandler))
	audits.SetRuns(run)
	r := Receiver{Audits: audits, Grace: time.Minute, Kinds: func(context.Context, []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
		return map[uuid.UUID]identity.Kind{run.asked.Assistant: identity.KindAssistant}, nil
	}}
	bot, asker, nobody := run.asked.Assistant.String(), run.asked.Asker.String(), uuid.UUID{}.String()
	of := func(action audit.Action, target, cited string) audit.Entry {
		return audit.Entry{Action: action, Target: target, Actor: run.asked.Assistant, Details: map[string]string{
			audit.Run: cited, "channel": run.asked.Channel.String(), audit.RequestedBy: uuid.NewV7().String(),
		}}
	}
	reply := "messages/" + run.id.String()
	for name, tc := range map[string]struct {
		entry        audit.Entry
		at           time.Time
		actor, asker string
		counted      bool
	}{
		"forged asker":      {of(audit.AssistantAnswered, reply, run.id.String()), now, bot, asker, true},
		"another target":    {of(audit.AssistantAnswered, "messages/"+uuid.NewV7().String(), run.id.String()), now, nobody, "", true},
		"too late":          {of(audit.AssistantAnswered, reply, run.id.String()), now.Add(2 * time.Minute), nobody, "", true},
		"no run action":     {of(audit.ConnectorSkillsImported, "connectors/1", run.id.String()), now, bot, "", false},
		"run without grant": {of(audit.AssistantAnswered, reply, uuid.NewV7().String()), now, bot, "", false},
		"woken run":         {of(audit.AssistantAnswered, "messages/"+run.woken.String(), run.woken.String()), now, bot, "", false},
		"person as actor":   {audit.Entry{Action: audit.ConnectorSkillsImported, Actor: run.asked.Asker}, now, nobody, "", false},
	} {
		r.Now = func() time.Time { return tc.at }
		h := audit.Handed{Entry: tc.entry}
		why, err := r.asWork(t.Context(), &h)
		marked := map[string]string{"woken run": run.id.String()}[name] == h.Entry.Details[audit.Woken] &&
			(name != "run without grant" || h.Entry.Details[audit.RunUnverified] != "" && h.Entry.Details[audit.Run] == "")
		if err != nil || !marked || h.Entry.Actor.String() != tc.actor || h.Entry.Details[audit.RequestedBy] != tc.asker || (why != "") != tc.counted {
			t.Errorf("%s: chained %+v, %q, %v", name, h.Entry, why, err)
		}
	}
}
