// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package extract reads the text of a PDF or an Office file in a process
// of its own: such a file is anyone's, and its parser can loop, grow or
// inflate without end on a crafted one. The api runs the binary's
// extract-text role (Child) for each file with a time limit and reads at
// most a bound of its output (Runner); the role caps its own memory,
// pages, parts and inflated bytes and is the first the kernel's
// out-of-memory killer takes, so a bad file costs one short process.
package extract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Kind is a file's format, the role's argument.
type Kind string

// The kinds read.
const (
	PDF  Kind = "pdf"
	DOCX Kind = "docx"
	PPTX Kind = "pptx"
	XLSX Kind = "xlsx"
)

// Kinds are the kinds the role reads.
var Kinds = []Kind{PDF, DOCX, PPTX, XLSX}

// The bounds of one file's reading.
const (
	// MaxFile is the largest file read, in bytes: a mail's attachment.
	MaxFile = 20 << 20
	// MaxPages is the most pages of a PDF read.
	MaxPages = 500
	// MaxMemory caps the role's data: the parser's, a page's text; with
	// MaxAtOnce of them 256 MiB beside the api's own (OPERATIONS.md).
	MaxMemory = 128 << 20
	// MaxAtOnce is how many files are read at the same time; a further
	// one waits.
	MaxAtOnce = 2
	// Timeout is how long a file's reading may take.
	Timeout = 10 * time.Second
)

// ErrUnreadable is a file whose text could not be read in the bounds.
var ErrUnreadable = errors.New("extract: the file's text could not be read")

// Runner runs the role: command is the binary and its arguments; at
// most MaxAtOnce at a time.
type Runner struct {
	command []string
	timeout time.Duration
	slots   chan struct{}
}

// NewRunner runs command as the role, each within timeout (Timeout when
// zero).
func NewRunner(command []string, timeout time.Duration) *Runner {
	if timeout == 0 {
		timeout = Timeout
	}
	return &Runner{command: command, timeout: timeout, slots: make(chan struct{}, MaxAtOnce)}
}

// Text is the text of the content of kind, at most maxBytes of it; the
// bool says that the file holds more than was read.
func (r *Runner) Text(ctx context.Context, content []byte, kind Kind, maxBytes int) (string, bool, error) {
	if r == nil || len(r.command) == 0 || !slices.Contains(Kinds, kind) {
		return "", false, ErrUnreadable
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return "", false, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	args := append(slices.Clone(r.command[1:]), string(kind))
	// #nosec G204 -- the binary itself with a fixed role and a known kind, set by the wire
	cmd := exec.CommandContext(ctx, r.command[0], args...)
	cmd.Stdin = bytes.NewReader(content)
	cmd.Env = []string{} // the role needs none of the api's settings
	out := &capped{left: len(whole) + maxBytes}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return "", false, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	if text, ok := strings.CutPrefix(out.b.String(), partial); ok {
		return text, true, nil
	}
	text, ok := strings.CutPrefix(out.b.String(), whole)
	if !ok {
		return "", false, fmt.Errorf("%w: the role did not say whether it read it all", ErrUnreadable)
	}
	return text, out.left < 0, nil
}

// What the role writes before the text: whether it is the whole file's.
const (
	whole   = "="
	partial = "<"
)

// capped keeps the first left bytes written and drops the rest, left
// below zero then.
type capped struct {
	b    bytes.Buffer
	left int
}

func (c *capped) Write(p []byte) (int, error) {
	n := min(len(p), max(c.left, 0))
	c.b.Write(p[:n])
	c.left -= len(p)
	return len(p), nil
}

// Child is the role: the file of the kind its last argument names on
// in, its text on out, at most maxBytes of it, within MaxMemory, after a
// byte that says whether that is all of it (whole, partial).
func Child(ctx context.Context, args []string, in io.Reader, out io.Writer, maxBytes int) (err error) {
	limitMemory()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%w: %v", ErrUnreadable, p)
		}
	}()
	if len(args) == 0 || !slices.Contains(Kinds, Kind(args[len(args)-1])) {
		return fmt.Errorf("%w: name the kind: %v", ErrUnreadable, Kinds)
	}
	kind := Kind(args[len(args)-1])
	content, err := read(in)
	if err != nil {
		return err
	}
	var text string
	var cut bool
	if kind == PDF {
		text, cut, err = pdfText(ctx, content, maxBytes)
	} else {
		text, cut, err = officeText(ctx, content, kind, maxBytes)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	all := whole
	if cut || len(text) > maxBytes {
		all = partial
	}
	_, err = io.WriteString(out, all+text[:min(len(text), maxBytes)])
	return err
}

// read is the file on in, in one buffer of its bound: a growing one would
// hold it more than once within MaxMemory. A larger file is refused, since
// a file cut short is another file.
func read(in io.Reader) ([]byte, error) {
	b := make([]byte, MaxFile+1)
	n, err := io.ReadFull(in, b)
	switch {
	case err == nil:
		return nil, fmt.Errorf("%w: larger than %d bytes", ErrUnreadable, MaxFile)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return b[:n], nil
	default:
		return nil, err
	}
}

// limitMemory caps the process's data, so a file that grows without end
// ends the process instead of the host's memory, and offers it first to
// the out-of-memory killer (Linux; elsewhere the file is missing). A
// race build keeps its data unlimited: the detector maps shadow memory
// beside every heap page, which Linux counts as data, so the limit would
// end it on its first allocations (ThreadSanitizer's exit status 66).
func limitMemory() {
	debug.SetMemoryLimit(MaxMemory / 2)
	if !raceBuild {
		_ = syscall.Setrlimit(syscall.RLIMIT_DATA, &syscall.Rlimit{Cur: MaxMemory, Max: MaxMemory})
	}
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0o600)
}
