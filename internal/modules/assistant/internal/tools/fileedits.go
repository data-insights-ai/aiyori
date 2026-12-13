// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// searchFiles finds the files whose path or name matches in.Names and the
// lines of text files that match in.re, within maxMatches and
// maxSearched bytes a file; the matched lines are what the response phase
// may redact.
func (a *Kit) searchFiles(ctx context.Context, j chat.AnswerJob, in fileCall) (ToolOutput, error) {
	files, err := a.Workspace.List(ctx, j.ReplyID)
	if err != nil {
		return ToolOutput{}, workspaceError(err)
	}
	var named, lines []string
	skipped := 0
	for _, f := range files {
		if !workfiles.Under(f.Path, in.Dir) || !nameMatches(in.Names, f.Path) {
			continue
		}
		named = append(named, f.Path)
		if in.Pattern == "" || len(lines) >= maxMatches {
			continue
		}
		if f.Size > maxSearched {
			skipped++
			continue
		}
		content, _, err := a.Workspace.Read(ctx, j.ReplyID, f.Path)
		if err != nil {
			return ToolOutput{}, workspaceError(err)
		}
		lines = matching(lines, f.Path, content, in.re)
	}
	type result struct {
		Files   []string `json:"files,omitempty"`
		Lines   []string `json:"lines,omitempty"`
		Skipped int      `json:"skippedLargeFiles,omitzero"`
		Note    string   `json:"note,omitzero"`
	}
	out := result{Skipped: skipped}
	if in.Pattern == "" {
		out.Files = named[:min(len(named), maxListed)]
	}
	if len(lines) >= maxMatches {
		out.Note = "There may be more matches; search more narrowly."
	}
	return ToolOutput{Texts: lines, Encode: func(texts []string) (string, error) {
		out.Lines = texts
		encoded, err := json.Marshal(out)
		return string(encoded), err
	}}, nil
}

// nameMatches says a path, or its last name, matches pattern; an empty
// pattern matches all.
func nameMatches(pattern, p string) bool {
	if pattern == "" {
		return true
	}
	full, _ := path.Match(pattern, p)
	base, _ := path.Match(pattern, path.Base(p))
	return full || base
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// writeFile writes the whole file. Like any write of the conversation's,
// it is refused while the answer is held for its asker: the workspace is
// everyone's there.
func (a *Kit) writeFile(ctx context.Context, j chat.AnswerJob, in fileCall) (ToolOutput, error) {
	if err := a.notHeld(ctx, j.ReplyID); err != nil {
		return ToolOutput{}, err
	}
	if len(in.Content) > workfiles.MaxFileBytes {
		return ToolOutput{}, workspaceError(workfiles.ErrFull)
	}
	if err := a.Workspace.Write(ctx, j.ReplyID, in.Path, []byte(in.Content)); err != nil {
		return ToolOutput{}, workspaceError(err)
	}
	return Plain(fmt.Sprintf("Wrote %s (%d bytes).", in.Path, len(in.Content))), nil
}

// editFile replaces in.Old, which must occur exactly once, by in.New.
func (a *Kit) editFile(ctx context.Context, j chat.AnswerJob, in fileCall) (ToolOutput, error) {
	if err := a.notHeld(ctx, j.ReplyID); err != nil {
		return ToolOutput{}, err
	}
	content, _, err := a.Workspace.Read(ctx, j.ReplyID, in.Path)
	if err != nil {
		return ToolOutput{}, workspaceError(err)
	}
	if !utf8.Valid(content) {
		return ToolOutput{}, refusal{in.Path + " is not text."}
	}
	switch n := strings.Count(string(content), in.Old); n {
	case 1:
	case 0:
		return ToolOutput{}, refusal{"old does not occur in " + in.Path + "; read the file and copy the passage exactly."}
	default:
		return ToolOutput{}, refusal{fmt.Sprintf("old occurs %d times in %s; give more of the passage around it, so it occurs once.", n, in.Path)}
	}
	changed := strings.Replace(string(content), in.Old, in.New, 1)
	if err := a.Workspace.Write(ctx, j.ReplyID, in.Path, []byte(changed)); err != nil {
		return ToolOutput{}, workspaceError(err)
	}
	return Plain(fmt.Sprintf("Changed %s (%d bytes now).", in.Path, len(changed))), nil
}

// attachFiles attaches files to the answer, where the conversation sees
// them; refused while the answer is held for its asker.
func (a *Kit) attachFiles(ctx context.Context, j chat.AnswerJob, in fileCall) (ToolOutput, error) {
	if err := a.notHeld(ctx, j.ReplyID); err != nil {
		return ToolOutput{}, err
	}
	ids, complete, err := a.Workspace.Attach(ctx, j.ReplyID, in.Paths)
	if err != nil && len(ids) == 0 {
		return ToolOutput{}, workspaceError(err)
	}
	attached := make([]string, len(ids))
	for i, id := range ids {
		attached[i] = id.String()
	}
	out := map[string]any{"attached": attached}
	if !complete {
		out["note"] = "Not every file could be attached; the ones listed are on your answer."
	}
	encoded, err := json.Marshal(out)
	return Plain(string(encoded)), err
}

// matching adds the lines of a text file that match re to lines, up to
// maxMatches; a file that is no text has none.
func matching(lines []string, path string, content []byte, re *regexp.Regexp) []string {
	if !utf8.Valid(content) {
		return lines
	}
	for i, line := range strings.Split(string(content), "\n") {
		if len(lines) >= maxMatches {
			break
		}
		if re.MatchString(line) {
			lines = append(lines, path+":"+strconv.Itoa(i+1)+": "+cut(line, 500))
		}
	}
	return lines
}
