// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package extract

import (
	"archive/zip"
	"bytes"
	"strconv"
	"strings"
	"testing"
)

// office is an Office file with parts.
func office(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range parts {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The text of Office files comes from their parts in order, a line per
// paragraph; a spreadsheet's shared strings stand in its cells.
func TestTheTextOfAnOfficeFile(t *testing.T) {
	t.Parallel()
	doc := office(t, map[string]string{
		"word/document.xml": `<w:document xmlns:w="w"><w:body>` +
			`<w:p><w:r><w:t>Offer for</w:t></w:r><w:r><w:t> ACME</w:t></w:r></w:p><w:p><w:r><w:t>Price: 10</w:t></w:r></w:p>` +
			`</w:body></w:document>`,
		"word/styles.xml": `<x>not text</x>`,
	})
	if text, cut, err := officeText(t.Context(), doc, DOCX, 1000); err != nil || cut || text != "Offer for ACME\nPrice: 10\n" {
		t.Errorf("docx %q %v", text, err)
	}
	slides := office(t, map[string]string{
		"ppt/slides/slide10.xml": `<p:sld xmlns:a="a"><a:p><a:t>Ten</a:t></a:p></p:sld>`,
		"ppt/slides/slide2.xml":  `<p:sld xmlns:a="a"><a:p><a:t>Two</a:t></a:p></p:sld>`,
	})
	if text, _, _ := officeText(t.Context(), slides, PPTX, 1000); text != "Two\nTen\n" {
		t.Errorf("pptx %q", text)
	}
	sheet := office(t, map[string]string{
		"xl/sharedStrings.xml": `<sst><si><t>Seat</t></si><si><t>Support</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData>` +
			`<row><c t="s"><v>0</v></c><c><v>10</v></c></row><row><c t="s"><v>1</v></c><c><v>200</v></c></row>` +
			`</sheetData></worksheet>`,
	})
	if text, cut, err := officeText(t.Context(), sheet, XLSX, 1000); err != nil || cut || text != "Seat\t10\t\nSupport\t200\t\n" {
		t.Errorf("xlsx %q %v", text, err)
	}
}

// An Office file of many parts that inflate to much is read within one
// budget: at most maxParts parts and the bytes left of all of them.
func TestAZipBombCostsNoMoreThanItsBudget(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	empty := strings.Repeat("<a/>", 400_000)
	for i := range maxParts + 50 {
		w, err := z.Create("ppt/slides/slide" + strconv.Itoa(i) + ".xml")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("<s>" + empty + "</s>"))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	r := &partReader{ctx: t.Context(), left: 2 << 20, maxBytes: 1 << 20}
	zr, _ := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	var out strings.Builder
	for _, f := range zr.File {
		if err := r.text(f, &out); err != nil {
			break
		}
	}
	if r.parts > 2 || r.left > 0 {
		t.Errorf("read %d parts, %d bytes left", r.parts, r.left)
	}
}

// A sheet that names one long shared string in every cell grows its text
// no further than the budget: each copy is charged, and the walk stops
// once the text passes its bound.
func TestRepeatedSharedStringsCostTheirCopies(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 100_000)
	cells := strings.Repeat(`<c t="s"><v>0</v></c>`, 100_000) // 10 GB if every copy were written
	sheet := office(t, map[string]string{
		"xl/sharedStrings.xml":     "<sst><si><t>" + long + "</t></si></sst>",
		"xl/worksheets/sheet1.xml": "<worksheet><sheetData><row>" + cells + "</row></sheetData></worksheet>",
	})
	text, cut, err := officeText(t.Context(), sheet, XLSX, 800_000)
	if err != nil || !cut || len(text) > 900_000 || len(text) < 100_000 {
		t.Errorf("%d bytes, %v", len(text), err)
	}
	text, cut, err = officeText(t.Context(), sheet, XLSX, 1<<30)
	if err != nil || !cut || len(text) > maxInflated+len(long)+1 {
		t.Errorf("past the budget: %d bytes, %v", len(text), err)
	}
}

// A long document, whose formatting is far larger than its words, is read
// whole; one past the budget is read up to it and says so, also when only
// a spreadsheet's strings were too many: its cells then stay empty and
// never show a string's number.
func TestALongOfficeFileIsReadOrSaysItIsCut(t *testing.T) {
	t.Parallel()
	const budget = 1 << 20
	run := `<w:p><w:pPr><w:rPr><w:sz val="` + strings.Repeat("2", 1000) + `"/></w:rPr></w:pPr><w:r><w:t>word</w:t></w:r></w:p>`
	doc := func(paragraphs int) []byte {
		return office(t, map[string]string{"word/document.xml": "<w:body>" + strings.Repeat(run, paragraphs) + "<w:p><w:t>the end</w:t></w:p></w:body>"})
	}
	text, cut, err := officeText(t.Context(), doc(5000), DOCX, 800_000) // 5 MiB
	if err != nil || cut || !strings.HasSuffix(text, "the end\n") {
		t.Errorf("a long document: %d bytes, %v, %v", len(text), cut, err)
	}
	text, cut, err = officeWithin(t.Context(), doc(budget/1000), DOCX, 800_000, budget)
	if err != nil || !cut || !strings.HasPrefix(text, "word\nword\n") {
		t.Errorf("past the budget: %d bytes, %v, %v", len(text), cut, err)
	}
	pad := strings.Repeat("x", 1000)
	strs := "<si><t>Seat</t></si>" + strings.Repeat("<si><t>"+pad+"</t></si>", budget/1000) + "<si><t>last</t></si>"
	sheet := office(t, map[string]string{
		"xl/sharedStrings.xml": "<sst>" + strs + "</sst>",
		"xl/worksheets/sheet1.xml": `<sheetData><row><c t="s"><v>0</v></c><c><v>10</v></c><c t="s"><v>` +
			strconv.Itoa(budget/1000+1) + `</v></c></row></sheetData>`,
	})
	text, cut, err = officeWithin(t.Context(), sheet, XLSX, 800_000, budget)
	if err != nil || !cut || text != "Seat\t10\t\t\n" {
		t.Errorf("too many strings: %q, %v, %v", text, cut, err)
	}
}
