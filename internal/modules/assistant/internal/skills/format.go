// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"bytes"
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// The bounds of a skill: its files together, their count and a path. A
// skill is instructions and a few files, and travels in one request of
// at most maxSkillBody (internal/app), base64 included.
const (
	MaxSize  = 2 << 20
	MaxFiles = 200
	maxPath  = 255
)

// skillFile is the file every skill has, at its root.
const skillFile = "SKILL.md"

// networkKey is the key of SKILL.md's metadata that declares the network
// (offline when absent).
const networkKey = "network"

// apiKey is the key of SKILL.md's metadata that declares what the scripts
// read through the API (nothing when absent).
const apiKey = "api"

// Manifest is what a SKILL.md declares, and whether the skill holds
// scripts.
type Manifest struct {
	Name          string
	Description   string
	License       string
	Compatibility string
	AllowedTools  string
	Network       Network
	// API is metadata.api: what its scripts read of Aiyori.
	API API
	// Resources are what one run of its scripts needs (metadata.cpu,
	// metadata.memory, metadata.timeout), the defaults when absent.
	Resources runs.Resources
	// Scripts says the skill holds code: a file under scripts/, one that
	// starts with "#!" or one with the extension of a script.
	Scripts bool
}

// name is the format's rule: lowercase letters and digits, single hyphens
// between them, at most 64 characters.
var name = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// fields are the frontmatter fields the format defines.
var fields = []string{"name", "description", "license", "compatibility", "metadata", "allowed-tools"}

// scriptExtensions mark a file as code wherever it is.
var scriptExtensions = []string{".sh", ".bash", ".zsh", ".py", ".js", ".mjs", ".cjs", ".ts", ".rb", ".pl", ".php", ".ps1", ".bat", ".cmd", ".exe", ".jar"}

// Parse checks files against the Agent Skills format and returns what
// SKILL.md declares, with the files at their paths in the skill: a single
// folder that holds them all is the skill's own and taken off, and its
// name must be the skill's. A refusal is an *Invalid.
func Parse(files []File) (Manifest, []File, error) {
	files, folder, err := normalize(files)
	if err != nil {
		return Manifest{}, nil, err
	}
	i := slices.IndexFunc(files, func(f File) bool { return f.Path == skillFile })
	if i < 0 {
		return Manifest{}, nil, invalid(ReasonNoSkillFile, "")
	}
	m, _, err := parseSkillFile(files[i].Content)
	if err != nil {
		return Manifest{}, nil, err
	}
	if folder != "" && folder != m.Name {
		return Manifest{}, nil, invalid(ReasonNameMismatch, folder)
	}
	m.Scripts = slices.ContainsFunc(files, isScript)
	return m, files, nil
}

// normalize checks the paths, count and size of files, sorts them by
// path and takes off a folder they all share, which it returns.
func normalize(files []File) ([]File, string, error) {
	if len(files) == 0 {
		return nil, "", invalid(ReasonEmpty, "")
	}
	if len(files) > MaxFiles {
		return nil, "", invalid(ReasonTooLarge, fmt.Sprintf("more than %d files", MaxFiles))
	}
	size := 0
	out := make([]File, len(files))
	for i, f := range files {
		if !validPath(f.Path) {
			return nil, "", invalid(ReasonPath, printable(f.Path))
		}
		size += len(f.Content)
		out[i] = f
	}
	if size > MaxSize {
		return nil, "", invalid(ReasonTooLarge, fmt.Sprintf("more than %d bytes", MaxSize))
	}
	folder := sharedFolder(out)
	if folder != "" {
		for i := range out {
			out[i].Path = strings.TrimPrefix(out[i].Path, folder+"/")
		}
	}
	slices.SortFunc(out, func(a, b File) int { return cmp.Compare(a.Path, b.Path) })
	for i := 1; i < len(out); i++ {
		if out[i].Path == out[i-1].Path {
			return nil, "", invalid(ReasonPath, out[i].Path)
		}
	}
	return out, folder, nil
}

// validPath is a relative, clean path of printable UTF-8 with forward
// slashes: no "..", no empty segment, no leading slash.
func validPath(p string) bool {
	if p == "" || len(p) > maxPath || !utf8.ValidString(p) || path.Clean(p) != p || path.IsAbs(p) || strings.HasPrefix(p, "../") || p == ".." || p == "." {
		return false
	}
	return !strings.ContainsFunc(p, func(r rune) bool { return r == '\\' || !unicode.IsPrint(r) })
}

// printable is p for a refusal's text, cut and without what does not
// print.
func printable(p string) string {
	p = strings.ToValidUTF8(p, "?")
	p = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, p)
	if len(p) > maxPath {
		p = p[:maxPath]
	}
	return p
}

// sharedFolder is the first segment every path has under it, unless
// SKILL.md is at the root already.
func sharedFolder(files []File) string {
	first, _, ok := strings.Cut(files[0].Path, "/")
	if !ok {
		return ""
	}
	for _, f := range files {
		if !strings.HasPrefix(f.Path, first+"/") {
			return ""
		}
	}
	return first
}

func isScript(f File) bool {
	return strings.HasPrefix(f.Path, "scripts/") || bytes.HasPrefix(f.Content, []byte("#!")) ||
		slices.Contains(scriptExtensions, strings.ToLower(path.Ext(f.Path)))
}

// parseSkillFile reads SKILL.md: YAML frontmatter between two "---"
// lines, then the body in Markdown.
func parseSkillFile(content []byte) (Manifest, string, error) {
	raw, err := Frontmatter(content)
	if err != nil {
		return Manifest{}, "", err
	}
	_, body, _ := frontmatter(content)
	for key := range raw {
		if !slices.Contains(fields, key) {
			return Manifest{}, "", invalid(ReasonUnknownField, printable(key))
		}
	}
	m, err := manifestOf(raw)
	return m, body, err
}

// Frontmatter is the YAML frontmatter of SKILL.md's content as a map, so
// an imported skill's can be checked against what its server listed.
func Frontmatter(content []byte) (map[string]any, error) {
	front, _, ok := frontmatter(content)
	var raw map[string]any
	if !ok || yaml.Unmarshal([]byte(front), &raw) != nil || raw == nil {
		return nil, invalid(ReasonFrontmatter, skillFile)
	}
	return raw, nil
}

// frontmatter splits SKILL.md, which must be UTF-8, into its frontmatter
// and its body.
func frontmatter(content []byte) (string, string, bool) {
	if !utf8.Valid(content) {
		return "", "", false
	}
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return "", "", false
	}
	front, body, ok := strings.Cut(rest, "\n---")
	if !ok {
		return "", "", false
	}
	// The closing line is "---" alone.
	if body != "" && body[0] != '\n' {
		return "", "", false
	}
	return front, strings.TrimLeft(body, "\n"), true
}

func manifestOf(raw map[string]any) (Manifest, error) {
	var m Manifest
	var err error
	if m.Name, err = text(raw, "name", ReasonName, 1, 64); err != nil {
		return Manifest{}, err
	}
	if !name.MatchString(m.Name) {
		return Manifest{}, invalid(ReasonName, "name")
	}
	if m.Description, err = text(raw, "description", ReasonDescription, 1, 1024); err != nil {
		return Manifest{}, err
	}
	if m.License, err = text(raw, "license", ReasonLicense, 0, 500); err != nil {
		return Manifest{}, err
	}
	if m.Compatibility, err = text(raw, "compatibility", ReasonCompatibility, 0, 500); err != nil {
		return Manifest{}, err
	}
	if m.AllowedTools, err = text(raw, "allowed-tools", ReasonAllowedTools, 0, 1000); err != nil {
		return Manifest{}, err
	}
	values, err := metadataOf(raw["metadata"])
	if err != nil {
		return Manifest{}, err
	}
	if m.Network, err = network(values); err != nil {
		return Manifest{}, err
	}
	if m.API, err = api(values, m.Network); err != nil {
		return Manifest{}, err
	}
	m.Resources, err = resources(values)
	return m, err
}

// text is the string field key, between least and most characters; an
// absent optional field (least 0) is empty.
func text(raw map[string]any, key string, r Reason, least, most int) (string, error) {
	v, present := raw[key]
	if !present && least == 0 {
		return "", nil
	}
	s, ok := v.(string)
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); !ok || n < max(least, 1) || n > most {
		return "", invalid(r, key)
	}
	return s, nil
}

// metadataOf checks metadata, a map of strings (numbers and booleans as
// YAML reads them pass as their text); none is an empty map.
func metadataOf(metadata any) (map[string]any, error) {
	if metadata == nil {
		return map[string]any{}, nil
	}
	values, ok := metadata.(map[string]any)
	if !ok {
		return nil, invalid(ReasonMetadata, "metadata")
	}
	for key, v := range values {
		switch v.(type) {
		case string, int, float64, bool:
		default:
			return nil, invalid(ReasonMetadata, "metadata."+printable(key))
		}
	}
	return values, nil
}

// network reads the declaration of the network, offline when absent.
func network(values map[string]any) (Network, error) {
	v, present := values[networkKey]
	if !present {
		return Offline, nil
	}
	switch n := Network(fmt.Sprint(v)); n {
	case Offline, Internet:
		return n, nil
	default:
		return "", invalid(ReasonNetwork, "metadata."+networkKey)
	}
}

// api reads what the scripts read through the API, nothing when absent;
// only an internet skill may read, since an offline sandbox reaches
// nothing.
func api(values map[string]any, n Network) (API, error) {
	v, present := values[apiKey]
	if !present {
		return APINone, nil
	}
	if a := API(fmt.Sprint(v)); a == APIRead && n == Internet {
		return a, nil
	}
	return "", invalid(ReasonAPI, "metadata."+apiKey)
}
