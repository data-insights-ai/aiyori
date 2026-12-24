// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import "strings"

const (
	// MaxRounds bounds a repeat step's rounds whatever ends it.
	MaxRounds = 200
	// maxRepeatMinutes is the longest a repeat step goes on: a run's
	// deadline of 30 days.
	maxRepeatMinutes = 43200
)

// repeatKind runs its steps again every N minutes until a button of the
// run is pressed, an entry of the run is done, a time passed or its
// rounds are used up (docs/explanation/workflows.md, "Steps"). Its steps
// read the values before it and their own; the steps after it read only
// its results, since a round's values go when the next one starts.
var repeatKind = Kind{Name: "repeat", Fields: []Field{
	{Name: "everyMinutes", Type: FieldNumber, Required: true, Min: 1, Max: MaxIntervalMinutes,
		Doc: "minutes from one round's start to the next, at least the policy's shortest interval; a round that takes longer is followed at once"},
	{Name: "do", Type: FieldSteps, Required: true, Doc: "the steps of a round; the first round starts at once"},
	{Name: "untilPressed", Type: FieldMessage, Doc: "stop once someone pressed a button of this message, one an earlier post step with buttons posted"},
	{Name: "untilDone", Type: FieldEntry, Doc: "stop once this entry of the record, the trigger's or an earlier step's, is done"},
	{Name: "forMinutes", Type: FieldNumber, Min: 1, Max: maxRepeatMinutes, Doc: "start no round N minutes after the first"},
	{Name: "rounds", Type: FieldNumber, Min: 1, Max: MaxRounds, Doc: "at most N rounds; 200 when absent"},
}, Results: map[string]ValueType{"rounds": ValueNumber, "endedBy": ValueChoice, "pressedBy": ValuePerson},
	ResultValues: map[string][]string{"endedBy": {"pressed", "done", "time", "rounds"}}, check: checkRepeat}

// checkRepeat records the step's interval for the policy, and lets
// untilPressed name only a message with buttons: no press ever ends the
// wait for another one.
func checkRepeat(n node, c *checker) {
	if every, ok := n.fields["everyMinutes"].(float64); ok {
		c.out.Intervals = append(c.out.Intervals, Interval{Path: n.path + "/everyMinutes", Minutes: int(every)})
	}
	v, _ := n.fields["untilPressed"].(string)
	ref, whole := wholeReference(v)
	if !whole {
		return
	}
	id, step := strings.CutPrefix(strings.TrimSuffix(ref, ".message"), "steps.")
	if !step || !c.pressable[id] {
		c.add(n.path+"/untilPressed", CodePressable, nil)
	}
}
