// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package workfiles is the assistant workspace (docs/explanation/agent-tools.md#the-workspace):
// the files of a conversation's workspace, which the api keeps (their
// bytes in the blob store, encrypted like attachments, their names in
// assistant.workspace_files) and the work role reaches through the api's
// internal routes (workfiles/routes), naming its run. The api reads the
// conversation from that run, never from the request.
package workfiles

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"
)

// The bounds of a workspace beside its size (Bounds.MaxBytes).
const (
	MaxFiles     = 1000
	MaxFileBytes = 8 << 20
	MaxPathBytes = 512
	MaxPathParts = 20
	// MaxAttach is how many files one attach_file call attaches.
	MaxAttach = 3
)

// The defaults of AI_WORKSPACE_MAX_MB and AI_WORKSPACE_TTL.
const (
	DefaultMaxBytes = 25 << 20
	DefaultTTL      = 7 * 24 * time.Hour
)

// Bounds are a workspace's size in all and how long it stays unused.
type Bounds struct {
	MaxBytes int64
	TTL      time.Duration
}

// The errors the model reads, in its own words (tools.ToolError).
var (
	// ErrPath: not a relative path of plain names within the bounds.
	ErrPath = errors.New("workspace: not a valid path")
	// ErrFull: the change would pass the workspace's bounds.
	ErrFull = errors.New("workspace: over its bounds")
	// ErrNoFile: no such file in the workspace.
	ErrNoFile = errors.New("workspace: no such file")
	// ErrHeld: the answer is held for the person who asked (it read their
	// own data), so it writes nothing others there read.
	ErrHeld = errors.New("workspace: the answer is held for the person who asked")
)

// File is a file of a workspace as the model sees it.
type File struct {
	Path      string
	Size      int64
	UpdatedAt time.Time
}

// Content is a file with its bytes, on its way in or out of a sandbox.
type Content struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
}

// Conversation is what a workspace belongs to: a thread of a channel, or
// a direct conversation itself (Thread zero).
type Conversation struct {
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
}

// CleanPath checks a path the model or a sandbox names and returns it as
// stored: relative, its parts plain names joined by "/", a leading "./"
// dropped. "." and ".." parts, empty parts, a backslash, a control
// character and invalid UTF-8 are refused, so no spelling reaches another
// workspace's file, a blob key or a path outside the sandbox's copy.
func CleanPath(p string) (string, error) {
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	if p == "" || len(p) > MaxPathBytes || !utf8.ValidString(p) || strings.HasPrefix(p, "/") ||
		strings.ContainsFunc(p, func(r rune) bool { return r == '\\' || unicode.IsControl(r) }) {
		return "", ErrPath
	}
	parts := strings.Split(p, "/")
	if len(parts) > MaxPathParts {
		return "", ErrPath
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || len(part) > 255 {
			return "", ErrPath
		}
	}
	return p, nil
}

// CleanDir is CleanPath for a folder, where empty is the workspace's root.
func CleanDir(p string) (string, error) {
	p = strings.TrimSuffix(p, "/")
	if p == "" || p == "." {
		return "", nil
	}
	return CleanPath(p)
}

// Under reports whether a file's path is in dir ("" for all).
func Under(path, dir string) bool {
	return dir == "" || strings.HasPrefix(path, dir+"/")
}

// Attachment is a file of the conversation as read_file reads it: its
// name, its type as chat keeps it, and its bytes.
type Attachment struct {
	Name        string
	ContentType string
	Content     []byte
}
