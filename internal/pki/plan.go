// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pki

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Plan names the trust domain and every workload that gets a certificate.
// Deployments keep it in a file (deploy/compose/certs.json).
type Plan struct {
	TrustDomain string     `json:"trustDomain"`
	Workloads   []Workload `json:"workloads"`
}

// The file names a workload finds in its certificate directory.
const (
	CertFile = "tls.crt"
	KeyFile  = "tls.key"
	CAFile   = "ca.crt"
)

var workloadName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// LoadPlan reads and checks a plan file.
func LoadPlan(path string) (Plan, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the operator names the plan file
	if err != nil {
		return Plan{}, fmt.Errorf("read plan: %w", err)
	}
	var plan Plan
	if err := json.Unmarshal(data, &plan, json.RejectUnknownMembers(true)); err != nil {
		return Plan{}, fmt.Errorf("parse plan %s: %w", path, err)
	}
	return plan, plan.validate()
}

func (p Plan) validate() error {
	if !workloadName.MatchString(p.TrustDomain) {
		return fmt.Errorf("plan: trust domain %q is not a lower-case name", p.TrustDomain)
	}
	if len(p.Workloads) == 0 {
		return errors.New("plan: no workloads")
	}
	seen := map[string]bool{}
	for _, w := range p.Workloads {
		if !workloadName.MatchString(w.Name) {
			return fmt.Errorf("plan: workload name %q is not a lower-case name", w.Name)
		}
		if seen[w.Name] {
			return fmt.Errorf("plan: workload %q is listed twice", w.Name)
		}
		seen[w.Name] = true
	}
	return nil
}

// Sync makes outDir/<workload> hold a valid certificate, key and CA
// certificate for every workload of the plan, issuing only what is missing
// or due for renewal. It returns the names of the workloads it issued for.
func (a *Authority) Sync(p Plan, outDir string, now time.Time) ([]string, error) {
	var issued []string
	for _, w := range p.Workloads {
		dir := filepath.Join(outDir, w.Name)
		renewed, err := a.syncWorkload(w, p.TrustDomain, dir, now)
		if err != nil {
			return issued, fmt.Errorf("workload %s: %w", w.Name, err)
		}
		if renewed {
			issued = append(issued, w.Name)
		}
	}
	return issued, nil
}

func (a *Authority) syncWorkload(w Workload, trustDomain, dir string, now time.Time) (bool, error) {
	if err := ensureDir(dir, w.Group); err != nil {
		return false, err
	}
	if err := a.syncCA(dir); err != nil {
		return false, err
	}
	current, err := fs.ReadFile(os.DirFS(dir), CertFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("read certificate: %w", err)
	}
	if !a.NeedsRenewal(current, w, trustDomain, now) {
		return false, nil
	}
	leaf, err := a.Issue(w, trustDomain, now)
	if err != nil {
		return false, err
	}
	// The key first: a workload that notices the new certificate finds its
	// key already in place.
	if err := writeFileAtomic(filepath.Join(dir, KeyFile), leaf.KeyPEM, 0o640, w.Group); err != nil {
		return false, err
	}
	if err := writeFileAtomic(filepath.Join(dir, CertFile), leaf.CertPEM, 0o644, w.Group); err != nil {
		return false, err
	}
	return true, nil
}

func (a *Authority) syncCA(dir string) error {
	current, err := fs.ReadFile(os.DirFS(dir), CAFile)
	if err == nil && bytes.Equal(current, a.bundle) {
		return nil
	}
	return writeFileAtomic(filepath.Join(dir, CAFile), a.bundle, 0o644, -1)
}

// writeFileAtomic replaces path in one rename, so a reader sees the old
// or the new content, never a partial file. gid -1 keeps the group.
func writeFileAtomic(path string, data []byte, mode os.FileMode, gid int) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	name := tmp.Name()
	// Removing fails harmlessly once the rename moved the file away.
	defer func() { _ = os.Remove(name) }()
	if err := tmp.Chmod(mode); err != nil {
		return errors.Join(fmt.Errorf("chmod %s: %w", path, err), tmp.Close())
	}
	if gid >= 0 {
		if err := tmp.Chown(-1, gid); err != nil {
			return errors.Join(fmt.Errorf("chown %s: %w", path, err), tmp.Close())
		}
	}
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(fmt.Errorf("write %s: %w", path, err), tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// ensureDir creates a workload's directory, readable by its group only.
func ensureDir(dir string, gid int) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	// MkdirAll keeps the mode of a directory that exists, such as a volume
	// mount point.
	if err := os.Chmod(dir, 0o750); err != nil { //nolint:gosec // G302: a directory needs x to be entered
		return fmt.Errorf("chmod %s: %w", dir, err)
	}
	if gid >= 0 {
		if err := os.Chown(dir, -1, gid); err != nil {
			return fmt.Errorf("chown %s: %w", dir, err)
		}
	}
	return nil
}
