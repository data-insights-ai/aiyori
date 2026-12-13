// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package moduletest checks a module's parts against the contract in the
// module's own tests.
package moduletest

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"iter"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Export runs a module's export for person and returns it decoded as the
// contract's PersonalDataExport. It fails the test when the part writes a
// field its fragment does not declare in x-personal-data, leaves out one
// it does, or writes a value the contract does not describe.
func Export(t testing.TB, name string, p module.Personal, person uuid.UUID) api.PersonalDataExport {
	t.Helper()
	write, err := p.Export(t.Context(), person)
	if err != nil {
		t.Fatal(err)
	}
	w := &fields{}
	write(w)
	if w.err != nil {
		t.Fatal(w.err)
	}
	written := slices.Sorted(slices.Values(w.names))
	if declared := slices.Sorted(slices.Values(api.PersonalFields[name])); !slices.Equal(written, declared) {
		t.Errorf("module %s writes %v into the export, its fragment declares %v (x-personal-data)", name, written, declared)
	}
	var out api.PersonalDataExport
	if err := json.Unmarshal(w.object(), &out, json.RejectUnknownMembers(true)); err != nil {
		t.Errorf("module %s writes what PersonalDataExport does not describe: %v", name, err)
	}
	return out
}

// fields is an export of one part's fields.
type fields struct {
	names  []string
	values []jsontext.Value
	err    error
}

// Items implements module.ExportWriter.
func (f *fields) Items(name string, items iter.Seq2[any, error]) {
	var all []any
	for v, err := range items {
		if err != nil {
			f.err = err
			return
		}
		all = append(all, v)
	}
	raw, err := json.Marshal(all, json.FormatNilSliceAsNull(false))
	if err != nil {
		f.err = err
		return
	}
	f.names = append(f.names, name)
	f.values = append(f.values, raw)
}

func (f *fields) object() []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, name := range f.names {
		if i > 0 {
			b.WriteByte(',')
		}
		raw, _ := json.Marshal(name)
		b.Write(raw)
		b.WriteByte(':')
		b.Write(f.values[i])
	}
	b.WriteByte('}')
	return b.Bytes()
}
