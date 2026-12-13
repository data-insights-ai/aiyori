// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hostarchive_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/importstest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/hostarchive"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

func write(t *testing.T, name string, body []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOnlyARegularFileWithinTheLimitOpens(t *testing.T) {
	dir := t.TempDir()
	archive := write(t, "export.zip", []byte("PK zip"))
	link := filepath.Join(dir, "link.zip")
	if err := os.Symlink(archive, link); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "fifo.zip")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		path  string
		limit int64
		want  string
	}{
		"missing":   {filepath.Join(dir, "none.zip"), 1 << 20, "does not exist: mount"},
		"directory": {dir, 1 << 20, "not a regular file"},
		"pipe":      {fifo, 1 << 20, "not a regular file"},
		"symlink":   {link, 1 << 20, "symbolic link"},
		"too large": {archive, 3, "at most"},
	} {
		if f, _, err := hostarchive.Open(c.path, c.limit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
			if f != nil {
				_ = f.Close()
			}
		}
	}
	f, size, err := hostarchive.Open(archive, 1<<20)
	if err != nil || size != 6 {
		t.Fatalf("a regular file: %d, %v", size, err)
	}
	_ = f.Close()
}

func TestAnUnreadableFileNamesTheOwnerItNeeds(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	path := write(t, "export.zip", []byte("PK"))
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := hostarchive.Open(path, 1<<20); err == nil || !strings.Contains(err.Error(), "chmod 400 the zip") {
		t.Errorf("unreadable: %v", err)
	}
}

// admins is identity, of which the upload asks nothing.
type admins struct{ imports.People }

// The archive goes through the module's service: one object under the
// run's key, the run analyzing and queued, nobody's, audited as the
// operator's; a second one is refused while the first holds its archive.
func TestTheArchiveIsStoredByTheImportsService(t *testing.T) {
	store, blobs, trail := importstest.NewStore(), membackend.New(), &audittest.Recorder{}
	settings := imports.DefaultSettings
	settings.MaxArchiveSize = 1 // the browser's bound does not apply
	service := imports.NewService(imports.Ports{Store: store, Blobs: blobs, People: admins{}, Audit: trail}, settings)
	body := []byte("PK an export")
	path := write(t, "export.zip", body)
	var out bytes.Buffer
	if err := hostarchive.Run(t.Context(), service, path, "https://chat.example.org/admin/imports", &out); err != nil {
		t.Fatal(err)
	}
	queued := store.TakeQueued()
	if len(queued) != 1 || !strings.Contains(out.String(), queued[0].String()) || !strings.Contains(out.String(), "/admin/imports") {
		t.Fatalf("queued %v, printed %q", queued, out.String())
	}
	run, err := store.Run(t.Context(), queued[0])
	if err != nil || run.State != imports.StateAnalyzing || run.ArchiveSize != int64(len(body)) || run.CreatedBy != nil {
		t.Errorf("run %+v, %v", run, err)
	}
	r, _, err := blobs.Get(t.Context(), mattermost.ArchiveKey(run.ID))
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := io.ReadAll(r)
	_ = r.Close()
	if !bytes.Equal(stored, body) || blobs.Len() != 1 {
		t.Errorf("stored %q in %d objects", stored, blobs.Len())
	}
	if e := trail.Last(t); e.Action != audit.ImportCreated || e.Details["by"] != "operator" || e.Actor != (uuid.UUID{}) || e.Details["bytes"] != "12" {
		t.Errorf("audit %+v", e)
	}
	err = hostarchive.Run(t.Context(), service, path, "https://chat.example.org/admin/imports", io.Discard)
	if !errors.Is(err, imports.ErrConflict) || !strings.Contains(err.Error(), "/admin/imports") {
		t.Errorf("a second archive: %v", err)
	}
}
