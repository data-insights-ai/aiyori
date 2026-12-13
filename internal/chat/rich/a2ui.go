// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rich

import (
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// UI is the interactive part of a message in A2UI's component model (the
// declarative agent-to-user interface format): a flat list of components
// that name each other by id, the one with the id "root" on top. It is
// data, never HTML or script: the web app renders only the components of
// Aiyori's catalog (Catalog) from the design system, and ParseUI refuses
// every other component when the message is posted.
type UI struct {
	Components []Component `json:"components"`
}

// Component is one element of a UI. Which fields a component takes
// depends on its kind; ParseUI refuses a field another kind takes.
type Component struct {
	ID        string `json:"id"`
	Component string `json:"component"`
	// Children name the components of a Column or a Row, in order.
	Children []string `json:"children,omitzero"`
	// Text is a Text's plain text: no Markdown, no HTML.
	Text string `json:"text,omitzero"`
	// Variant styles a Text (body, caption, heading) or a Button
	// (primary, secondary, danger).
	Variant string `json:"variant,omitzero"`
	// Label names a Button or a field for everyone, screen readers too.
	Label string `json:"label,omitzero"`
	// Action is what a Button answers: its name, sent to the sender.
	Action string `json:"action,omitzero"`
	// Name is a field's key in an answer's values.
	Name      string         `json:"name,omitzero"`
	Multiline bool           `json:"multiline,omitzero"`
	Required  bool           `json:"required,omitzero"`
	MaxLength int            `json:"maxLength,omitzero"`
	Multiple  bool           `json:"multiple,omitzero"`
	Options   []ChoiceOption `json:"options,omitzero"`
	// Columns and Rows are a Table's header and cells, all plain text.
	Columns []string   `json:"columns,omitzero"`
	Rows    [][]string `json:"rows,omitzero"`
}

// ChoiceOption is one choice of a ChoicePicker: the value an answer sends and
// the label people see.
type ChoiceOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// The components of Aiyori's catalog.
const (
	ComponentColumn       = "Column"
	ComponentRow          = "Row"
	ComponentText         = "Text"
	ComponentDivider      = "Divider"
	ComponentTable        = "Table"
	ComponentButton       = "Button"
	ComponentTextField    = "TextField"
	ComponentCheckBox     = "CheckBox"
	ComponentChoicePicker = "ChoicePicker"
)

// The bounds of a UI, so a message stays something a person reads.
const (
	maxComponents = 60
	maxChildren   = 20
	maxDepth      = 5
	maxButtons    = 10
	maxFields     = 20
	maxOptions    = 20
	maxColumns    = 8
	maxRows       = 50
	maxUIText     = 2000
	maxLabel      = 80
	maxCell       = 200
	// maxFieldText is a TextField's longest answer and its default bound.
	maxFieldText = 2000
)

// catalog names what each component of the catalog takes besides id
// and component; checkComponent holds which of them it needs.
var catalog = map[string][]string{
	ComponentColumn:       {"children"},
	ComponentRow:          {"children"},
	ComponentText:         {"text", "variant"},
	ComponentDivider:      {},
	ComponentTable:        {"columns", "rows"},
	ComponentButton:       {"label", "action", "variant"},
	ComponentTextField:    {"label", "name", "multiline", "required", "maxLength"},
	ComponentCheckBox:     {"label", "name"},
	ComponentChoicePicker: {"label", "name", "options", "multiple", "required"},
}

// Catalog lists the components Aiyori renders, sorted.
func Catalog() []string {
	names := make([]string, 0, len(catalog))
	for name := range catalog {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

var (
	componentID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	// actionName also is the pattern of a field's name and an option's value.
	actionName = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
)

// ParseUI reads a UI from JSON and checks it strictly: unknown members,
// a component outside the catalog, a field its component does not take
// and every bound are refused with ErrInvalid.
func ParseUI(raw []byte) (UI, error) {
	var ui UI
	if err := json.Unmarshal(raw, &ui, json.RejectUnknownMembers(true)); err != nil {
		return UI{}, fmt.Errorf("%w: ui: not A2UI components of this catalog: %s", ErrInvalid, firstLine(err.Error()))
	}
	return ui, ui.Check()
}

// Check holds the UI to the catalog and its bounds.
func (ui UI) Check() error {
	if len(ui.Components) == 0 || len(ui.Components) > maxComponents {
		return uiInvalid("components", fmt.Sprintf("1 to %d", maxComponents))
	}
	byID := make(map[string]Component, len(ui.Components))
	for i, c := range ui.Components {
		if err := checkComponent(c); err != nil {
			return fmt.Errorf("%w (components[%d])", err, i)
		}
		if _, dup := byID[c.ID]; dup {
			return uiInvalid("components", "the id "+c.ID+" twice")
		}
		byID[c.ID] = c
	}
	if err := checkTree(byID); err != nil {
		return err
	}
	return checkInputs(ui.Components)
}

// checkComponent checks one component on its own.
func checkComponent(c Component) error {
	takes, ok := catalog[c.Component]
	if !ok {
		return uiInvalid("component", fmt.Sprintf("%q is not in the catalog (%s)", c.Component, strings.Join(Catalog(), ", ")))
	}
	if !componentID.MatchString(c.ID) {
		return uiInvalid("id", "1 to 64 of A-Z, a-z, 0-9, _ and -")
	}
	for _, field := range c.set() {
		if !slices.Contains(takes, field) {
			return uiInvalid(field, "a "+c.Component+" takes none")
		}
	}
	return checkKind(c)
}

// checkKind checks what a component of its kind needs.
func checkKind(c Component) error {
	switch c.Component {
	case ComponentColumn, ComponentRow:
		return checkCount("children", len(c.Children), 1, maxChildren)
	case ComponentText:
		return errorsOr(checkPlain("text", c.Text, maxUIText, true), checkVariant(c.Variant, "body", "caption", "heading"))
	case ComponentTable:
		return checkTable(c)
	case ComponentButton:
		return errorsOr(checkPlain("label", c.Label, maxLabel, false), checkName("action", c.Action), checkVariant(c.Variant, "primary", "secondary", "danger"))
	case ComponentTextField:
		if c.MaxLength < 0 || c.MaxLength > maxFieldText {
			return uiInvalid("maxLength", fmt.Sprintf("1 to %d", maxFieldText))
		}
		return errorsOr(checkPlain("label", c.Label, maxLabel, false), checkName("name", c.Name))
	case ComponentCheckBox:
		return errorsOr(checkPlain("label", c.Label, maxLabel, false), checkName("name", c.Name))
	case ComponentChoicePicker:
		return errorsOr(checkPlain("label", c.Label, maxLabel, false), checkName("name", c.Name), checkOptions(c.Options))
	}
	return nil
}

func checkTable(c Component) error {
	if err := checkCount("columns", len(c.Columns), 1, maxColumns); err != nil {
		return err
	}
	if len(c.Rows) > maxRows {
		return uiInvalid("rows", fmt.Sprintf("at most %d", maxRows))
	}
	for _, col := range c.Columns {
		if err := checkPlain("columns", col, maxLabel, false); err != nil {
			return err
		}
	}
	for _, row := range c.Rows {
		if len(row) != len(c.Columns) {
			return uiInvalid("rows", "a cell for every column")
		}
		for _, cell := range row {
			if utf8.RuneCountInString(cell) > maxCell || !plain(cell, false) {
				return uiInvalid("rows", fmt.Sprintf("cells of at most %d characters, without control characters", maxCell))
			}
		}
	}
	return nil
}

func checkOptions(options []ChoiceOption) error {
	if err := checkCount("options", len(options), 1, maxOptions); err != nil {
		return err
	}
	seen := make(map[string]bool, len(options))
	for _, o := range options {
		if err := errorsOr(checkName("options.value", o.Value), checkPlain("options.label", o.Label, maxLabel, false)); err != nil {
			return err
		}
		if seen[o.Value] {
			return uiInvalid("options", "the value "+o.Value+" twice")
		}
		seen[o.Value] = true
	}
	return nil
}

// checkTree checks that the components form one tree under "root": each
// child exists and has one parent, none is left out, and it is at most
// maxDepth deep.
func checkTree(byID map[string]Component) error {
	if _, ok := byID["root"]; !ok {
		return uiInvalid("components", `one with the id "root"`)
	}
	parents := map[string]bool{"root": true}
	var walk func(id string, depth int) error
	walk = func(id string, depth int) error {
		if depth > maxDepth {
			return uiInvalid("children", fmt.Sprintf("at most %d levels", maxDepth))
		}
		for _, child := range byID[id].Children {
			if _, ok := byID[child]; !ok || parents[child] {
				return uiInvalid("children", "each names another component once: "+child)
			}
			parents[child] = true
			if err := walk(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk("root", 1); err != nil {
		return err
	}
	if len(parents) != len(byID) {
		return uiInvalid("components", `every one a child of "root" or its children`)
	}
	return nil
}

// checkInputs bounds the buttons and fields and keeps field names apart.
func checkInputs(components []Component) error {
	buttons, names := 0, map[string]bool{}
	for _, c := range components {
		switch {
		case c.Component == ComponentButton:
			buttons++
		case c.field():
			if names[c.Name] {
				return uiInvalid("name", "the field "+c.Name+" twice")
			}
			names[c.Name] = true
		}
	}
	if buttons == 0 || buttons > maxButtons {
		return uiInvalid("components", fmt.Sprintf("1 to %d Buttons, which answer", maxButtons))
	}
	if len(names) > maxFields {
		return uiInvalid("components", fmt.Sprintf("at most %d fields", maxFields))
	}
	return nil
}

// set names the fields of c besides id and component that are not zero.
func (c Component) set() []string {
	var out []string
	for name, isSet := range map[string]bool{
		"children": len(c.Children) > 0, "text": c.Text != "", "variant": c.Variant != "", "label": c.Label != "",
		"action": c.Action != "", "name": c.Name != "", "multiline": c.Multiline, "required": c.Required,
		"maxLength": c.MaxLength != 0, "multiple": c.Multiple, "options": len(c.Options) > 0,
		"columns": len(c.Columns) > 0, "rows": len(c.Rows) > 0,
	} {
		if isSet {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// field reports whether c is answered with a value.
func (c Component) field() bool {
	return c.Component == ComponentTextField || c.Component == ComponentCheckBox || c.Component == ComponentChoicePicker
}

func checkCount(field string, n, lo, hi int) error {
	if n < lo || n > hi {
		return uiInvalid(field, fmt.Sprintf("%d to %d", lo, hi))
	}
	return nil
}

// checkPlain checks a text of 1 to max characters that is plain; lines
// allows line breaks.
func checkPlain(field, text string, maxLen int, lines bool) error {
	if n := utf8.RuneCountInString(text); n == 0 || n > maxLen || strings.TrimSpace(text) == "" || !plain(text, lines) {
		return uiInvalid(field, fmt.Sprintf("1 to %d characters of text, without control or format characters", maxLen))
	}
	return nil
}

// zeroWidthJoiner joins emoji into one: 👩‍💻
const zeroWidthJoiner = '\u200d'

// plain reports whether text is valid UTF-8 without control characters
// (line breaks only where lines allows them) and without format
// characters (Cf): a bidi control would make a label read otherwise than
// it is, and tag characters hide text a reader cannot see. Only the
// zero-width joiner stays, since emoji sequences are made of it.
func plain(text string, lines bool) bool {
	return utf8.ValidString(text) && !strings.ContainsFunc(text, func(r rune) bool {
		switch r {
		case '\n':
			return !lines
		case zeroWidthJoiner:
			return false
		}
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
}

func checkName(field, name string) error {
	if !actionName.MatchString(name) {
		return uiInvalid(field, "1 to 64 of A-Z, a-z, 0-9, _, ., : and -")
	}
	return nil
}

func checkVariant(v string, allowed ...string) error {
	if v != "" && !slices.Contains(allowed, v) {
		return uiInvalid("variant", "one of "+strings.Join(allowed, ", "))
	}
	return nil
}

// errorsOr is the first error of errs, nil without one.
func errorsOr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func uiInvalid(field, rule string) error {
	return fmt.Errorf("%w: ui.%s: %s", ErrInvalid, field, rule)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
