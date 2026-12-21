// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"encoding/json/v2"
	"time"
	"uuid"
)

// ScheduledAgent is a person's workflow that runs their agent on a
// schedule, as a recurring task did: the first run's time of day in its
// zone, daily, on weekdays or weekly on that run's weekday.
type ScheduledAgent struct {
	AgentID     uuid.UUID
	Instruction string
	// Repeat is daily, weekdays or weekly.
	Repeat   string
	TimeZone string
	First    time.Time
	// Place is where the agent answers (the person's direct conversation
	// with it), Reads a channel it reads beside it; zero for none.
	Place, Reads uuid.UUID
}

// dayNames are the schedule's names of the days, from Sunday as Go's.
var dayNames = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// Scheduled is the definition of s: a schedule trigger and one agent
// step. A zone that is not one keeps UTC.
func Scheduled(s ScheduledAgent) []byte {
	zone := s.TimeZone
	loc, err := time.LoadLocation(zone)
	if zone == "" || err != nil {
		zone, loc = "UTC", time.UTC
	}
	at := s.First.In(loc)
	trigger := map[string]any{"kind": "schedule", "times": []string{at.Format("15:04")}, "timeZone": zone}
	switch s.Repeat {
	case "weekdays":
		trigger["weekdays"] = dayNames[1:6]
	case "weekly":
		trigger["weekdays"] = []string{dayNames[at.Weekday()]}
	}
	step := map[string]any{"id": "agent", "kind": "agent", "agentId": s.AgentID.String(), "instruction": s.Instruction, "thread": "none"}
	if s.Place != (uuid.UUID{}) {
		step["place"] = s.Place.String()
	}
	if s.Reads != (uuid.UUID{}) {
		step["reads"] = s.Reads.String()
	}
	raw, err := json.Marshal(map[string]any{"trigger": trigger, "steps": []any{step}}, json.Deterministic(true))
	if err != nil {
		panic("definition: a definition of maps and strings: " + err.Error())
	}
	return raw
}
