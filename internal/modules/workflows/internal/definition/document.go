// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import "uuid"

const (
	// maxDocumentTitle is the documents module's longest title.
	maxDocumentTitle = 200
	// maxDocumentText is the longest text a step writes into a document,
	// before its values are filled in.
	maxDocumentText = 20000
)

// documentKind creates a document in a place or changes one: the channel
// document of the place, or one the trigger or an earlier step gave
// (docs/explanation/workflows.md, "Steps"). Its writer knows no block of
// a text that changes, so it names a part by its heading.
var documentKind = Kind{Name: "document", Fields: []Field{
	{Name: "write", Type: FieldChoice, Required: true, Values: []string{"create", "append", "section"},
		Doc: "create a document; append: the text goes to the end of one; or section: the text replaces what stands under a heading, " +
			"up to the next heading of its level, and heading and text go to the end when it is not there"},
	placeField,
	{Name: "document", Type: FieldDocument,
		Doc: "with append and section, the document, one the trigger or an earlier step gave; " +
			"the channel document of the place when absent, created when there is none"},
	{Name: "title", Type: FieldText, Max: maxDocumentTitle, Doc: "with create, the document's title"},
	{Name: "heading", Type: FieldText, Max: maxDocumentTitle, Doc: "with section, the heading's text"},
	{Name: "text", Type: FieldText, Required: true, Max: maxDocumentText,
		Doc: "what is written, in Markdown; in effect, or a suggestion where the workflow or the channel only proposes"},
}, Results: map[string]ValueType{
	"document": ValueDocument, "message": ValueMessage, "text": ValueText, "inEffect": ValueYesNo,
}, check: checkDocument}

// NewDocument is a step that creates a document in the channel its place
// names, zero for the workflow's own: always, or with Channel the channel's
// own document, where there is none yet.
type NewDocument struct {
	Path    string
	Place   uuid.UUID
	Channel bool
}

// checkDocument allows each way to write only the fields it reads: another one
// would do nothing, and its writer would think it does. A document lies
// in its own place, so none is named beside it.
func checkDocument(n node, c *checker) {
	write, _ := n.fields["write"].(string)
	for field, with := range map[string]string{"title": "create", "heading": "section"} {
		_, has := n.fields[field]
		switch {
		case write == with && !has:
			c.add(n.path+"/"+field, CodeNeeded, nil)
		case write != with && has:
			c.add(n.path+"/"+field, CodeUnknownField, nil)
		}
	}
	if _, named := n.fields["document"]; !named {
		c.newDocument(n, write)
		return
	}
	if _, place := n.fields["place"]; place {
		c.add(n.path+"/place", CodeUnknownField, nil)
	}
	if write == "create" {
		c.add(n.path+"/document", CodeUnknownField, nil)
	}
}

// newDocument records the step for the check of who creates documents, not
// one whose place only its run knows.
func (c *checker) newDocument(n node, write string) {
	d := NewDocument{Path: n.path + "/write", Channel: write != "create"}
	if v, named := n.fields["place"]; named {
		s, _ := v.(string)
		id, err := uuid.Parse(s)
		if err != nil {
			return
		}
		d.Place = id
	}
	c.out.Documents = append(c.out.Documents, d)
}
