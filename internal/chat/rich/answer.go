// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rich

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// FieldValue is the answer of one field: a TextField's text, a
// CheckBox's checked, a ChoicePicker's selected values.
type FieldValue struct {
	Text     string   `json:"text,omitzero"`
	Checked  bool     `json:"checked,omitzero"`
	Selected []string `json:"selected,omitzero"`
}

// CheckAnswer holds an answer to the UI: the action of one of its
// Buttons, a value only for its fields and of their kind, and every
// required field answered.
func (ui UI) CheckAnswer(action string, values map[string]FieldValue) error {
	hasAction := slices.ContainsFunc(ui.Components, func(c Component) bool {
		return c.Component == ComponentButton && c.Action == action
	})
	if !hasAction {
		return fmt.Errorf("%w: action: not one of the message's buttons", ErrInvalid)
	}
	fields := map[string]Component{}
	for _, c := range ui.Components {
		if c.field() {
			fields[c.Name] = c
		}
	}
	for name, v := range values {
		f, ok := fields[name]
		if !ok {
			return fmt.Errorf("%w: values.%s: not a field of the message", ErrInvalid, name)
		}
		if err := checkValue(f, v); err != nil {
			return err
		}
	}
	for name, f := range fields {
		if f.Required && empty(values[name]) {
			return fmt.Errorf("%w: values.%s: required", ErrInvalid, name)
		}
	}
	return nil
}

// checkValue holds a value to its field's kind.
func checkValue(f Component, v FieldValue) error {
	var rule string
	switch f.Component {
	case ComponentTextField:
		rule = textRule(f, v)
	case ComponentCheckBox:
		if v.Text != "" || len(v.Selected) > 0 {
			rule = "checked only"
		}
	default:
		rule = choiceRule(f, v)
	}
	if rule != "" {
		return fmt.Errorf("%w: values.%s: %s", ErrInvalid, f.Name, rule)
	}
	return nil
}

// textRule is the rule a text field's value breaks, "" when it holds.
func textRule(f Component, v FieldValue) string {
	limit := f.MaxLength
	if limit == 0 {
		limit = maxFieldText
	}
	if v.Checked || len(v.Selected) > 0 || utf8.RuneCountInString(v.Text) > limit || !plain(v.Text, f.Multiline) {
		return fmt.Sprintf("text of at most %d characters", limit)
	}
	return ""
}

// choiceRule is the rule a choice's value breaks, "" when it holds.
func choiceRule(f Component, v FieldValue) string {
	if v.Text != "" || v.Checked || (!f.Multiple && len(v.Selected) > 1) {
		return "selected only, one unless multiple"
	}
	if repeats(v.Selected) {
		return "selected: each option once"
	}
	for _, s := range v.Selected {
		if !slices.ContainsFunc(f.Options, func(o ChoiceOption) bool { return o.Value == s }) {
			return "selected: one of the options"
		}
	}
	return ""
}

// repeats reports whether a value is selected twice.
func repeats(selected []string) bool {
	sorted := slices.Sorted(slices.Values(selected))
	return len(slices.Compact(sorted)) != len(selected)
}

// empty reports whether v answers nothing: text of blanks only counts as
// none, so a required field takes no spaces for an answer.
func empty(v FieldValue) bool {
	return strings.TrimSpace(v.Text) == "" && !v.Checked && len(v.Selected) == 0
}
