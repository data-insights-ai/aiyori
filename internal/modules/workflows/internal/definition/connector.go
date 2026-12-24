// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"maps"
	"slices"
	"strings"
	"uuid"
)

// connectorKind calls one tool of a connector (docs/explanation/workflows.md,
// "Autonomy"). The connector and the tool are written in the definition;
// data fills the inputs alone, and one that says where the call goes needs
// a person's yes to that very call.
var connectorKind = Kind{Name: "connector", Fields: []Field{
	{Name: "connectorId", Type: FieldConnector, Required: true, Doc: "the connector, one the workflow may use where it runs"},
	{Name: "tool", Type: FieldText, Required: true, Max: 128, Doc: "the tool's name at the connector, written here"},
	{Name: "input", Type: FieldFields, Max: 50, Doc: "the tool's inputs, each a text, which becomes the type the tool names for it"},
	placeField,
	{Name: "deadlineMinutes", Type: FieldNumber, Min: 5, Max: 43200,
		Doc: "fail when nobody said yes to a call that asks within N minutes; 7 days when absent"},
}, Results: map[string]ValueType{"answer": ValueText}, Open: []string{"answer."}, check: checkConnector}

// Tool is a connector's tool a step calls, by the step's path.
type Tool struct {
	Path        string
	ConnectorID uuid.UUID
	Name        string
}

// checkConnector keeps data out of the tool's name and records the tool.
func checkConnector(n node, c *checker) {
	name, _ := n.fields["tool"].(string)
	if strings.Contains(name, "{{") {
		c.add(n.path+"/tool", CodePlainText, Params{"max": 128})
		return
	}
	raw, _ := n.fields["connectorId"].(string)
	if id, err := uuid.Parse(raw); err == nil && name != "" {
		c.out.Tools = append(c.out.Tools, Tool{Path: n.path, ConnectorID: id, Name: name})
		c.out.Inputs = append(c.out.Inputs, inputsOf(n)...)
	}
}

func inputsOf(n node) []Text {
	inputs, _ := n.fields["input"].(map[string]any)
	var out []Text
	for _, name := range slices.Sorted(maps.Keys(inputs)) {
		if s, ok := inputs[name].(string); ok {
			out = append(out, Text{Path: n.path + "/input/" + pointerKey.Replace(name), Text: s})
		}
	}
	return out
}
