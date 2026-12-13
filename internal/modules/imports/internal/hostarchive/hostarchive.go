// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package hostarchive is the operator's import of a Mattermost bulk
// export that lies on the host (aiyori import-archive): it opens the file,
// checks that it is a regular file within the ceiling, and hands it with
// its size to the imports service, which stores and checks it as it does
// an upload.
package hostarchive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// Uploader is the imports service's upload from the host.
type Uploader interface {
	UploadFromHost(ctx context.Context, body io.Reader, size int64) (imports.Run, error)
}

// Run stores the archive at path as a new import through service and
// tells the operator its id and where an admin goes on; admin is the
// import page's address. It prints no secret.
func Run(ctx context.Context, service Uploader, path, admin string, out io.Writer) error {
	f, size, err := Open(path, imports.MaxArchiveSize)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() // read-only: closing loses nothing
	run, err := service.UploadFromHost(ctx, f, size)
	if errors.Is(err, imports.ErrConflict) {
		return fmt.Errorf("%w (an admin finishes or deletes it at %s)", err, admin)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "import %s: archive stored (%d bytes), now analyzed\n"+
		"an admin goes on at %s: map the people, then start the import\n", run.ID, run.ArchiveSize, admin)
	return err
}

// Open opens path read-only as a regular file of at most limit bytes and
// returns it with its size. It refuses a symbolic link (it follows none),
// a device, pipe or directory, a file over the limit and one that changed
// between its check and its opening; an unreadable file names what the
// role needs.
func Open(path string, limit int64) (*os.File, int64, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, 0, opening(path, err)
	}
	if err := check(path, before, limit); err != nil {
		return nil, 0, err
	}
	// O_NOFOLLOW refuses a link swapped in since, O_NONBLOCK a pipe.
	flags := os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	f, err := os.OpenFile(path, flags, 0) //nolint:gosec // the operator names the file; it is checked before and after opening
	if err != nil {
		return nil, 0, opening(path, err)
	}
	after, err := f.Stat()
	if err == nil && !os.SameFile(before, after) {
		err = fmt.Errorf("%s changed while it was opened", path)
	}
	if err == nil {
		err = check(path, after, limit)
	}
	if err != nil {
		return nil, 0, errors.Join(err, f.Close())
	}
	return f, after.Size(), nil
}

func check(path string, info fs.FileInfo, limit int64) error {
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return fmt.Errorf("%s is a symbolic link: copy the export itself", path)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file", path)
	case info.Size() > limit:
		return fmt.Errorf("%w: %s holds %d bytes, at most %d GiB", imports.ErrTooLarge, path, info.Size(), limit>>30)
	}
	return nil
}

// opening explains why path could not be opened: a missing file is
// mostly a missing mount, an unreadable one belongs to another user.
func opening(path string, err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%s does not exist: mount the directory that holds the export (-v <host dir>:/import:ro) and name the file under it", path)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("%[1]s cannot be read by uid %[2]d, as which the command runs: "+
			"move the export into a directory of its own and give both to uid %[2]d "+
			"(install -d -m 700 -o %[2]d -g %[2]d <dir>; mv <zip> <dir>/; chown %[2]d:%[2]d and chmod 400 the zip), "+
			"then mount that directory read-only", path, os.Getuid())
	}
	return err
}
