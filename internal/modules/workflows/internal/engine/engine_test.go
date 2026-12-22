// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

const nested = `{"trigger":{"kind":"member"},"steps":[
  {"id":"a","kind":"wait","minutes":1},
  {"id":"b","kind":"condition","comparisons":[{"value":"{{trigger.member}}","op":"empty"}],
   "then":[{"id":"c","kind":"wait","minutes":1},{"id":"d","kind":"wait","minutes":1}],
   "otherwise":[{"id":"e","kind":"wait","minutes":1}]},
  {"id":"f","kind":"wait","minutes":1,"onFailure":"recover","recover":[{"id":"g","kind":"wait","minutes":1}]}
]}`

// A run goes through a definition in order, into a branch and out of it
// to the step after the one that holds it, and ends after the last.
func TestARunGoesFromStepToStep(t *testing.T) {
	p, err := engine.Parse([]byte(nested))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/steps/0": "/steps/1", "/steps/1/then/0": "/steps/1/then/1", "/steps/1/then/1": "/steps/2",
		"/steps/1/otherwise/0": "/steps/2", "/steps/2/recover/0": "", "/steps/2": "", "/steps/9": "", "/nothing": "",
	} {
		if got := p.Next(path); got != want {
			t.Errorf("after %s: %q, want %q", path, got, want)
		}
	}
	if got := p.Into("/steps/1", "then"); got != "/steps/1/then/0" {
		t.Errorf("into then: %q", got)
	}
	if got := p.Into("/steps/0", "then"); got != "" {
		t.Errorf("into a step without then: %q", got)
	}
	st, err := p.Step("/steps/1/otherwise/0")
	if err != nil || st.ID != "e" || st.Kind != "wait" {
		t.Errorf("step: %+v %v", st, err)
	}
	if _, err := p.Step("/steps/1/recover/0"); err == nil {
		t.Error("a path into a list the step does not hold")
	}
	if kinds := p.StepKinds(); len(kinds) != 7 || kinds["g"] != "wait" || kinds["b"] != "condition" {
		t.Errorf("kinds %v", kinds)
	}
}

func TestFillReplacesReferencesWithValues(t *testing.T) {
	values := map[string]string{"trigger.text": "hello"}
	resolve := func(ref string) (string, bool, error) { v, ok := values[ref]; return v, ok, nil }
	got, err := engine.Fill("Said: {{ trigger.text }}, {{steps.x.message}}.", resolve)
	if err != nil || got != "Said: hello, ." {
		t.Errorf("%q %v", got, err)
	}
}

func TestAConditionComparesValues(t *testing.T) {
	values := map[string]string{"a": "Urgent request", "n": "12", "t": "2026-01-02T10:00:00Z"}
	resolve := func(ref string) (string, bool, error) { v, ok := values[ref]; return v, ok, nil }
	cases := []struct {
		fields map[string]any
		want   bool
	}{
		{cond("all", cmpOf("{{a}}", "contains", "urgent")), true},
		{cond("all", cmpOf("{{a}}", "equals", "urgent request")), true},
		{cond("all", cmpOf("{{n}}", "greater", "9")), true},
		{cond("all", cmpOf("{{t}}", "greater", "2026-01-03T00:00:00Z")), false},
		{cond("all", cmpOf("{{missing}}", "empty", "")), true},
		{cond("all", cmpOf("{{a}}", "contains", "urgent"), cmpOf("{{n}}", "greater", "20")), false},
		{cond("any", cmpOf("{{a}}", "contains", "nothing"), cmpOf("{{n}}", "greater", "10")), true},
	}
	for i, c := range cases {
		got, err := engine.Holds(c.fields, resolve)
		if err != nil || got != c.want {
			t.Errorf("case %d: %v %v, want %v", i, got, err, c.want)
		}
	}
}

func cond(match string, comparisons ...any) map[string]any {
	return map[string]any{"match": match, "comparisons": comparisons}
}

func cmpOf(value, op, operand string) any {
	c := map[string]any{"value": value, "op": op}
	if op != "empty" {
		c["operand"] = operand
	}
	return c
}

// A schedule fires at its next time in its zone, on its weekdays or day
// of the month, or every N minutes.
func TestAScheduleFiresAtItsNextTime(t *testing.T) {
	vienna, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	friday := time.Date(2026, 12, 18, 10, 0, 0, 0, vienna) // a Friday
	cases := []struct {
		trigger map[string]any
		want    time.Time
	}{
		{map[string]any{"times": []any{"09:00", "17:30"}, "timeZone": "Europe/Vienna"}, time.Date(2026, 12, 18, 17, 30, 0, 0, vienna)},
		{map[string]any{"times": []any{"09:00"}, "weekdays": []any{"mon"}, "timeZone": "Europe/Vienna"}, time.Date(2026, 12, 21, 9, 0, 0, 0, vienna)},
		{map[string]any{"times": []any{"08:00"}, "dayOfMonth": float64(31), "timeZone": "Europe/Vienna"}, time.Date(2026, 12, 31, 8, 0, 0, 0, vienna)},
		{map[string]any{"everyMinutes": float64(15)}, time.Date(2026, 12, 18, 10, 15, 0, 0, vienna)},
	}
	for i, c := range cases {
		got, ok := engine.NextFire(c.trigger, friday)
		if !ok || !got.Equal(c.want) {
			t.Errorf("case %d: %v %v, want %v", i, got, ok, c.want)
		}
	}
	if _, ok := engine.NextFire(map[string]any{"times": []any{"09:00"}}, friday); ok {
		t.Error("times without a zone fire")
	}
	until := engine.WaitUntil(map[string]any{"until": "08:00", "timeZone": "Europe/Vienna"}, friday)
	if !until.Equal(time.Date(2026, 12, 19, 8, 0, 0, 0, vienna)) {
		t.Errorf("until: %v", until)
	}
	if got := engine.WaitUntil(map[string]any{"minutes": float64(30)}, friday); !got.Equal(friday.Add(30 * time.Minute)) {
		t.Errorf("minutes: %v", got)
	}
}

// Where the clocks change, no day is left out and no time of it either: a
// time they skip fires as much later as they skip, also when it so passes
// the day's next time, and one they repeat fires once.
func TestAScheduleKeepsItsTimesWhenTheClocksChange(t *testing.T) {
	const layout = "2006-01-02 15:04"
	for name, c := range map[string]struct {
		zone     string
		times    []any
		weekdays []any
		from     string
		want     []string
	}{
		"midnight skipped": {
			zone: "America/Santiago", times: []any{"09:00"}, from: "2027-09-04 08:00",
			want: []string{"2027-09-04 09:00", "2027-09-05 09:00", "2027-09-06 09:00"},
		},
		"midnight skipped, on its weekday": {
			zone: "America/Santiago", times: []any{"09:00"}, weekdays: []any{"sun"}, from: "2027-09-04 08:00",
			want: []string{"2027-09-05 09:00", "2027-09-12 09:00"},
		},
		"a skipped time beside the next": {
			zone: "Europe/Berlin", times: []any{"02:30", "03:00"}, from: "2027-03-27 12:00",
			want: []string{"2027-03-28 03:00", "2027-03-28 03:30", "2027-03-29 02:30"},
		},
		"a skipped time after another": {
			zone: "America/New_York", times: []any{"01:45", "02:30"}, from: "2027-03-13 12:00",
			want: []string{"2027-03-14 01:45", "2027-03-14 03:30", "2027-03-15 01:45"},
		},
		"a repeated time": {
			zone: "Europe/Berlin", times: []any{"02:30"}, from: "2027-10-30 12:00",
			want: []string{"2027-10-31 02:30", "2027-11-01 02:30"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			zone, err := time.LoadLocation(c.zone)
			if err != nil {
				t.Fatal(err)
			}
			at, err := time.ParseInLocation(layout, c.from, zone)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range c.want {
				next, ok := engine.NextFire(map[string]any{"times": c.times, "weekdays": c.weekdays, "timeZone": c.zone}, at)
				if got := next.In(zone).Format(layout); !ok || got != want {
					t.Fatalf("after %s: %s, want %s", at.In(zone).Format(layout), got, want)
				}
				at = next
			}
		})
	}
}
