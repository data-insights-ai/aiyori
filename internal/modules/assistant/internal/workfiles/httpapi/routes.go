// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi is the api's internal routes of the assistant
// workspaces and the work role's client of them (docs/explanation/agent-tools.md#the-workspace).
// Only the work role's certificate reaches them (the module's Endpoint,
// x-access internal). A request names a run: an answer that writes, or a
// command that runs; the api reads the workspace from it.
package httpapi

import (
	"bytes"
	"cmp"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// The routes on the api's internal port.
const (
	filesPath      = "/internal/assistant-runs/{run}/workspace/files"
	filePath       = "/internal/assistant-runs/{run}/workspace/file"
	attachPath     = "/internal/assistant-runs/{run}/workspace/attach"
	attachmentPath = "/internal/assistant-runs/{run}/attachments/{file}"
	commandPath    = "/internal/assistant-commands/{run}/workspace"
)

// Patterns are the routes Handler serves, as the module's fragment lists
// them (x-endpoints, x-access internal).
var Patterns = []string{
	http.MethodGet + " " + filesPath,
	http.MethodGet + " " + filePath,
	http.MethodPut + " " + filePath,
	http.MethodPost + " " + attachPath,
	http.MethodGet + " " + attachmentPath,
	http.MethodGet + " " + commandPath,
	http.MethodPut + " " + commandPath,
}

// The headers of a file: its name, URL-encoded, and why a request failed
// (problem), which the client turns back into workfiles' errors.
const (
	nameHeader    = "X-Aiyori-File-Name"
	typeHeader    = "X-Aiyori-Content-Type"
	problemHeader = "X-Aiyori-Problem"
)

// listed is a file in a listing.
type listed struct {
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// changes are what a command changed in its workspace.
type changes struct {
	Put    []workfiles.Content `json:"put"`
	Remove []string            `json:"remove"`
}

// Handler answers the routes on s; bounds caps a command's changes.
func Handler(s *workfiles.Service, bounds workfiles.Bounds) http.Handler {
	mux := http.NewServeMux()
	handlers := []http.HandlerFunc{
		func(w http.ResponseWriter, r *http.Request) { list(s, w, r) },
		func(w http.ResponseWriter, r *http.Request) { read(s, w, r) },
		func(w http.ResponseWriter, r *http.Request) { write(s, w, r) },
		func(w http.ResponseWriter, r *http.Request) { attach(s, w, r) },
		func(w http.ResponseWriter, r *http.Request) { attachment(s, w, r) },
		func(w http.ResponseWriter, r *http.Request) { contents(s, w, r) },
		func(w http.ResponseWriter, r *http.Request) { apply(s, bounds, w, r) },
	}
	for i, h := range handlers {
		mux.Handle(Patterns[i], h)
	}
	return mux
}

// runOf is the run the path names; ok false answers 404.
func runOf(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("run"))
	if err != nil {
		http.NotFound(w, r)
	}
	return id, err == nil
}

// fail answers err: a path, a full workspace, a missing file or a held
// answer by its problem; anything else, a run that is not one included, 404 without
// saying why.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, workfiles.ErrPath):
		w.Header().Set(problemHeader, "path")
		http.Error(w, "not a workspace path", http.StatusBadRequest)
	case errors.Is(err, workfiles.ErrFull), errors.Is(err, chat.ErrTooLarge):
		w.Header().Set(problemHeader, "full")
		http.Error(w, "over the bounds", http.StatusRequestEntityTooLarge)
	case errors.Is(err, workfiles.ErrNoFile):
		w.Header().Set(problemHeader, "nofile")
		http.NotFound(w, r)
	case errors.Is(err, workfiles.ErrHeld):
		w.Header().Set(problemHeader, "held")
		http.Error(w, "held for the person who asked", http.StatusConflict)
	default:
		http.NotFound(w, r)
	}
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, v)
}

func list(s *workfiles.Service, w http.ResponseWriter, r *http.Request) {
	run, ok := runOf(w, r)
	if !ok {
		return
	}
	files, err := s.List(r.Context(), run)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := make([]listed, len(files))
	for i, f := range files {
		out[i] = listed{Path: f.Path, Size: f.Size, UpdatedAt: f.UpdatedAt.UTC()}
	}
	answer(w, map[string]any{"files": out})
}

func read(s *workfiles.Service, w http.ResponseWriter, r *http.Request) {
	run, ok := runOf(w, r)
	if !ok {
		return
	}
	f, content, err := s.Read(r.Context(), run, r.URL.Query().Get("path"))
	if err != nil {
		fail(w, r, err)
		return
	}
	serve(w, f.Path, http.DetectContentType(content[:min(len(content), 512)]), content)
}

func write(s *workfiles.Service, w http.ResponseWriter, r *http.Request) {
	run, ok := runOf(w, r)
	if !ok {
		return
	}
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, workfiles.MaxFileBytes))
	if err != nil {
		fail(w, r, workfiles.ErrFull)
		return
	}
	if _, err := s.Write(r.Context(), run, r.URL.Query().Get("path"), content); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func attach(s *workfiles.Service, w http.ResponseWriter, r *http.Request) {
	run, ok := runOf(w, r)
	if !ok {
		return
	}
	var in struct {
		Paths []string `json:"paths"`
	}
	if json.UnmarshalRead(io.LimitReader(r.Body, 64<<10), &in) != nil {
		fail(w, r, workfiles.ErrPath)
		return
	}
	ids, err := s.Attach(r.Context(), run, in.Paths)
	if err != nil && len(ids) == 0 {
		fail(w, r, err)
		return
	}
	answer(w, map[string]any{"ids": ids, "complete": err == nil})
}

func attachment(s *workfiles.Service, w http.ResponseWriter, r *http.Request) {
	run, ok := runOf(w, r)
	if !ok {
		return
	}
	file, err := uuid.Parse(r.PathValue("file"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	att, content, err := s.Attachment(r.Context(), run, file)
	if err != nil {
		fail(w, r, err)
		return
	}
	serve(w, att.Name, cmp.Or(att.ContentType, "application/octet-stream"), content)
}

func contents(s *workfiles.Service, w http.ResponseWriter, r *http.Request) {
	run, ok := runOf(w, r)
	if !ok {
		return
	}
	files, err := s.Contents(r.Context(), run)
	if err != nil {
		fail(w, r, err)
		return
	}
	answer(w, map[string]any{"files": files})
}

func apply(s *workfiles.Service, bounds workfiles.Bounds, w http.ResponseWriter, r *http.Request) {
	run, ok := runOf(w, r)
	if !ok {
		return
	}
	var in changes
	// The bytes travel in base64: a third more, and the paths beside.
	if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, bounds.MaxBytes*4/3+1<<20), &in); err != nil {
		fail(w, r, workfiles.ErrFull)
		return
	}
	if err := s.Apply(r.Context(), run, in.Put, in.Remove); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// serve answers a file's bytes as an opaque body, never as a page a
// browser would render; its name and type travel in headers of their own.
func serve(w http.ResponseWriter, name, contentType string, content []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	w.Header().Set(nameHeader, url.PathEscape(name))
	w.Header().Set(typeHeader, contentType)
	_, _ = io.Copy(w, bytes.NewReader(content))
}
