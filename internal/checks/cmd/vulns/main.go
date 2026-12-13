// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Command vulns applies the source scans' exceptions (make vulns,
// docs/explanation/security.md, Supply chain):
//
//	vulns go EXCEPTIONS < govulncheck.json  # a called vulnerability with a fix
//	vulns web EXCEPTIONS < audit.json       # pnpm audit --json: one of severity high or above with a fix
//
// Each fails on a finding that no exception names. pnpm audit's own
// --ignore and --ignore-unfixable write the workspace's configuration
// instead of filtering one run, so its report is filtered here.
//
// An exception counts only until it expires, so the scan stops again
// after that; internal/checks keeps each one narrow and at most a month
// ahead.
package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// exception lets one vulnerability of one package version pass one scan.
type exception struct {
	Vulnerability string `yaml:"vulnerability"`
	Package       struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
	} `yaml:"package"`
	Scan    string `yaml:"scan"`
	Expires string `yaml:"expires"`
}

// active are the exceptions of scan that have not expired by today.
func active(raw []byte, scan string, today time.Time) ([]exception, error) {
	var file struct {
		Ignore []exception `yaml:"ignore"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	var out []exception
	for _, e := range file.Ignore {
		expires, err := time.Parse(time.DateOnly, e.Expires)
		if err != nil {
			return nil, fmt.Errorf("%s: expires: %w", e.Vulnerability, err)
		}
		if e.Scan == scan && expires.After(today) {
			out = append(out, e)
		}
	}
	return out, nil
}

// frame is one step of a govulncheck finding's trace; the first is the
// vulnerable symbol, its function empty unless Aiyori's code reaches it.
type frame struct {
	Module   string `json:"module"`
	Version  string `json:"version"`
	Function string `json:"function"`
}

// message is one value of govulncheck's JSON stream: its configuration
// comes first, then the findings count.
type message struct {
	Config  jsontext.Value `json:"config"`
	Finding *struct {
		OSV          string  `json:"osv"`
		FixedVersion string  `json:"fixed_version"`
		Trace        []frame `json:"trace"`
	} `json:"finding"`
}

// excepts says whether an exception names the vulnerability in the
// package version.
func excepts(excepted []exception, id, name, version string) bool {
	return slices.ContainsFunc(excepted, func(e exception) bool {
		return e.Vulnerability == id && e.Package.Name == name && e.Package.Version == version
	})
}

// goBlocking are the findings of govulncheck's stream that stop the scan,
// once each (goFinding).
func goBlocking(stream io.Reader, excepted []exception) ([]string, error) {
	var out []string
	started := false
	dec := jsontext.NewDecoder(stream)
	for {
		var m message
		err := json.UnmarshalDecode(dec, &m)
		if errors.Is(err, io.EOF) && started {
			return out, nil
		}
		if errors.Is(err, io.EOF) {
			return nil, errors.New("govulncheck wrote no report")
		}
		started = started || m.Config != nil
		if err != nil {
			return nil, fmt.Errorf("govulncheck's output: %w", err)
		}
		line, err := goFinding(m, excepted)
		if err != nil {
			return nil, err
		}
		if line != "" && !slices.Contains(out, line) {
			out = append(out, line)
		}
	}
}

// goFinding is the message as a finding that stops the scan, "id
// module@version (fixed in v)": a vulnerability Aiyori's code calls, that
// has a fix, and that no exception names; "" for any other message.
func goFinding(m message, excepted []exception) (string, error) {
	f := m.Finding
	if f == nil {
		return "", nil
	}
	// A finding that names no module cannot be told apart from one
	// Aiyori calls, so it stops the scan rather than pass.
	if len(f.Trace) == 0 || f.Trace[0].Module == "" {
		return "", fmt.Errorf("govulncheck's finding %s names no module", f.OSV)
	}
	at := f.Trace[0]
	if f.FixedVersion == "" || at.Function == "" || excepts(excepted, f.OSV, at.Module, at.Version) {
		return "", nil
	}
	return fmt.Sprintf("%s %s@%s (fixed in %s)", f.OSV, at.Module, at.Version, f.FixedVersion), nil
}

// auditReport is pnpm audit's JSON report, npm's format.
type auditReport struct {
	Advisories map[string]struct {
		GHSA     string `json:"github_advisory_id"`
		Module   string `json:"module_name"`
		Severity string `json:"severity"`
		Patched  string `json:"patched_versions"`
		Findings []struct {
			Version string `json:"version"`
		} `json:"findings"`
	} `json:"advisories"`
	Metadata *struct {
		Vulnerabilities struct {
			High     int `json:"high"`
			Critical int `json:"critical"`
		} `json:"vulnerabilities"`
	} `json:"metadata"`
}

// severities says which of npm's severities stop the scan; any other
// value, an empty one included, is no report this command understands.
var severities = map[string]bool{"info": false, "low": false, "moderate": false, "high": true, "critical": true}

// webBlocking are the advisories of pnpm audit's report that stop the
// scan: of severity high or above, with a patched version, in a package
// version no exception names, as "id package@version (patched v)".
func webBlocking(report io.Reader, excepted []exception) ([]string, error) {
	var r auditReport
	if err := json.UnmarshalRead(report, &r); err != nil {
		return nil, fmt.Errorf("pnpm audit's report is not one: %w", err)
	}
	if r.Advisories == nil || r.Metadata == nil {
		return nil, errors.New("pnpm audit's report lacks its advisories or metadata")
	}
	var out []string
	read := 0
	for id, a := range r.Advisories {
		stops, known := severities[strings.ToLower(a.Severity)]
		if !known {
			return nil, fmt.Errorf("pnpm audit's advisory %s has the severity %q", id, a.Severity)
		}
		if !stops {
			continue
		}
		read++
		if a.Patched == "" || a.Patched == "<0.0.0" {
			continue
		}
		for _, f := range a.Findings {
			if !excepts(excepted, a.GHSA, a.Module, f.Version) {
				out = append(out, fmt.Sprintf("%s %s@%s (patched %s)", a.GHSA, a.Module, f.Version, a.Patched))
			}
		}
	}
	// The summary counts what the advisories should hold; none read means
	// the report's shape changed under this command.
	if counted := r.Metadata.Vulnerabilities.High + r.Metadata.Vulnerabilities.Critical; counted > 0 && read == 0 {
		return nil, fmt.Errorf("pnpm audit counts %d high or critical vulnerabilities but lists none", counted)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func run(args []string, stdin io.Reader, stdout io.Writer, today time.Time) error {
	scans := map[string]func(io.Reader, []exception) ([]string, error){"go": goBlocking, "web": webBlocking}
	if len(args) != 2 || scans[args[0]] == nil {
		return errors.New("usage: vulns go|web EXCEPTIONS < report")
	}
	scan, file := args[0], args[1]
	raw, err := os.ReadFile(file) //nolint:gosec // the Makefile names the file
	if err != nil {
		return err
	}
	excepted, err := active(raw, scan, today)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	found, err := scans[scan](stdin, excepted)
	if err != nil {
		return err
	}
	for _, f := range found {
		if _, err := fmt.Fprintln(stdout, f); err != nil {
			return err
		}
	}
	if len(found) > 0 {
		return fmt.Errorf("%d known vulnerabilities have a fix: take it in its own commit, or add an exception to %s", len(found), file)
	}
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, time.Now().UTC().Truncate(24*time.Hour)); err != nil {
		fmt.Fprintln(os.Stderr, "vulns:", err)
		os.Exit(1)
	}
}
