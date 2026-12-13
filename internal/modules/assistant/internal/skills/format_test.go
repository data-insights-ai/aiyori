// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

const releaseSkill = `---
name: release-notes
description: Writes release notes from merged changes. Use when someone asks for release notes.
license: Apache-2.0
metadata:
  network: internet
  version: 1.0
---
# Release notes

Group the changes by kind and read references/style.md first.
`

func folder(name string, extra ...skills.File) []skills.File {
	files := []skills.File{{Path: name + "/SKILL.md", Content: []byte(releaseSkill)}}
	for _, f := range extra {
		f.Path = name + "/" + f.Path
		files = append(files, f)
	}
	return files
}

func TestAFolderInTheFormatIsParsedWithoutItsFolder(t *testing.T) {
	m, files, err := skills.Parse(folder("release-notes", skills.File{Path: "references/style.md", Content: []byte("Short.")}))
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "release-notes" || m.License != "Apache-2.0" || m.Network != skills.Internet || m.Scripts {
		t.Errorf("manifest %+v", m)
	}
	if len(files) != 2 || files[0].Path != "SKILL.md" || files[1].Path != "references/style.md" {
		t.Errorf("files %+v", files)
	}
}

func TestScriptsAreFoundWhereverTheyAre(t *testing.T) {
	for _, f := range []skills.File{
		{Path: "scripts/notes.txt", Content: []byte("x")},
		{Path: "tool", Content: []byte("#!/bin/sh\necho")},
		{Path: "assets/build.PY", Content: []byte("print()")},
	} {
		m, _, err := skills.Parse(folder("release-notes", f))
		if err != nil || !m.Scripts {
			t.Errorf("%s: scripts %v, %v", f.Path, m.Scripts, err)
		}
	}
}

// skill is a skill of one SKILL.md with the frontmatter front.
func skill(front string) []skills.File {
	return []skills.File{{Path: "SKILL.md", Content: []byte("---\n" + front + "\n---\nBody")}}
}

func TestAnInvalidSkillIsRefusedWithItsReason(t *testing.T) {
	cases := map[string]struct {
		files []skills.File
		want  skills.Reason
	}{
		"no files":          {nil, skills.ReasonEmpty},
		"no SKILL.md":       {[]skills.File{{Path: "README.md", Content: []byte("x")}}, skills.ReasonNoSkillFile},
		"no frontmatter":    {[]skills.File{{Path: "SKILL.md", Content: []byte("# Title")}}, skills.ReasonFrontmatter},
		"unclosed":          {[]skills.File{{Path: "SKILL.md", Content: []byte("---\nname: a\n")}}, skills.ReasonFrontmatter},
		"not YAML":          {skill("name: [a"), skills.ReasonFrontmatter},
		"unknown field":     {skill("name: a\ndescription: b\ntools: x"), skills.ReasonUnknownField},
		"uppercase name":    {skill("name: Release\ndescription: b"), skills.ReasonName},
		"double hyphen":     {skill("name: a--b\ndescription: b"), skills.ReasonName},
		"no name":           {skill("description: b"), skills.ReasonName},
		"no description":    {skill("name: a"), skills.ReasonDescription},
		"long description":  {skill("name: a\ndescription: " + strings.Repeat("x", 1025)), skills.ReasonDescription},
		"empty compat":      {skill("name: a\ndescription: b\ncompatibility: ''"), skills.ReasonCompatibility},
		"nested metadata":   {skill("name: a\ndescription: b\nmetadata:\n  x:\n    y: z"), skills.ReasonMetadata},
		"unknown network":   {skill("name: a\ndescription: b\nmetadata:\n  network: lan"), skills.ReasonNetwork},
		"offline api":       {skill("name: a\ndescription: b\nmetadata:\n  api: read"), skills.ReasonAPI},
		"writing api":       {skill("name: a\ndescription: b\nmetadata:\n  network: internet\n  api: write"), skills.ReasonAPI},
		"other folder name": {folder("notes"), skills.ReasonNameMismatch},
		"parent path":       {append(skill("name: a\ndescription: b"), skills.File{Path: "../x", Content: nil}), skills.ReasonPath},
		"absolute path":     {append(skill("name: a\ndescription: b"), skills.File{Path: "/etc/x", Content: nil}), skills.ReasonPath},
		"backslash":         {append(skill("name: a\ndescription: b"), skills.File{Path: `a\b`, Content: nil}), skills.ReasonPath},
		"twice":             {append(skill("name: a\ndescription: b"), skills.File{Path: "SKILL.md", Content: nil}), skills.ReasonPath},
		"too large":         {append(skill("name: a\ndescription: b"), skills.File{Path: "big", Content: make([]byte, skills.MaxSize)}), skills.ReasonTooLarge},
		"too many":          {make([]skills.File, skills.MaxFiles+1), skills.ReasonTooLarge},
	}
	for name, c := range cases {
		_, _, err := skills.Parse(c.files)
		invalid, ok := errors.AsType[*skills.Invalid](err)
		if !ok || invalid.Reason != c.want || !errors.Is(err, assistant.ErrInvalidInput) {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, content := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAnArchiveIsUnpackedWithoutWhatMacOSAdds(t *testing.T) {
	files, err := skills.Unpack(zipOf(t, map[string]string{
		"release-notes/SKILL.md": releaseSkill, "release-notes/.DS_Store": "x", "__MACOSX/release-notes/._SKILL.md": "x",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := skills.Parse(files); err != nil || len(files) != 1 {
		t.Errorf("files %d: %v", len(files), err)
	}
	_, err = skills.Unpack([]byte("not a zip"))
	if invalid, ok := errors.AsType[*skills.Invalid](err); !ok || invalid.Reason != skills.ReasonArchive {
		t.Errorf("garbage: %v", err)
	}
	_, err = skills.Unpack(zipOf(t, map[string]string{"SKILL.md": strings.Repeat("x", skills.MaxSize+1)}))
	if invalid, ok := errors.AsType[*skills.Invalid](err); !ok || invalid.Reason != skills.ReasonTooLarge {
		t.Errorf("large: %v", err)
	}
}

func TestTheDigestChangesWithAnyFile(t *testing.T) {
	a := []skills.File{{Path: "SKILL.md", Content: []byte("x")}, {Path: "b", Content: []byte("y")}}
	b := []skills.File{{Path: "SKILL.md", Content: []byte("x")}, {Path: "b", Content: []byte("z")}}
	c := []skills.File{{Path: "SKILL.mdb", Content: nil}, {Path: "b", Content: []byte("y")}}
	if again := skills.Digest(slices.Clone(a)); again != skills.Digest(a) || skills.Digest(a) == skills.Digest(b) || skills.Digest(a) == skills.Digest(c) {
		t.Error("the digest does not pin the files")
	}
	if !strings.HasPrefix(skills.Digest(a), "sha256:") || len(skills.Digest(a)) != 71 {
		t.Errorf("digest %s", skills.Digest(a))
	}
}

// An internet skill may declare that its scripts read the run's channel
// through the API; without the declaration they read nothing.
func TestAnInternetSkillMayDeclareThatItReadsTheAPI(t *testing.T) {
	m, _, err := skills.Parse(skill("name: a\ndescription: b\nmetadata:\n  network: internet\n  api: read"))
	if err != nil || m.API != skills.APIRead {
		t.Errorf("manifest %+v, %v; want api read", m, err)
	}
	if m, _, err := skills.Parse(folder("release-notes")); err != nil || m.API != skills.APINone {
		t.Errorf("manifest %+v, %v; want no api", m, err)
	}
}
