// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package importing imports a server's skills (MCP Skills extension) in
// the work role: as the person who asked, on the connection of the
// connector's scope, every file verified against the listing, into the
// assistant module's skills (module.Core.Skills).
package importing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"path"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// Callers rebuilds the person who asked for an import as they are now;
// identity.Service answers it (ErrNotFound once they are disabled).
type Callers interface {
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}

// Runtime is what an import needs of connectors.Runtime: the connection
// of a side.
type Runtime interface {
	SignIn(ctx context.Context, srv connectors.Server, side connectors.Side, owner uuid.UUID) (connectors.Endpoint, error)
}

// Ports are what the importer works with.
type Ports struct {
	Runtime Runtime
	// Scopes and Skills are the assistant module's (connectors.Late), in
	// whose scopes an import is managed and into which it stores.
	Scopes  connectors.Scopes
	Skills  connectors.Skills
	Store   connectors.Store
	Remote  connectors.Remote
	Callers Callers
	Audit   connectors.Audit
	// Now is time.Now when nil.
	Now func() time.Time
}

// Importer imports a server's skills in the work role, which opens the
// connection's tokens, as the person who asked, and stores them in the
// assistant module's skills (Ports.Skills).
type Importer struct{ Ports }

// New returns the importer on its ports.
func New(p Ports) *Importer {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Importer{p}
}

// Import imports the skills of the connector's server into its scope
// (MCP Skills extension): every file of a skill is read and verified
// against the digest and size the server listed, its frontmatter against
// the listing's, and the skill is stored only whole. Each waits for
// approval like an uploaded one. The connector records how it went; a
// skill left out names its problem. An error is the queue's to retry.
func (im *Importer) Import(ctx context.Context, connectorID, requestedBy, keyID uuid.UUID) error {
	c, err := im.Store.Connector(ctx, connectorID)
	if errors.Is(err, connectors.ErrNotFound) {
		// A run before may have stored skills before the connector went:
		// its removal is told again (removedMeanwhile).
		return im.Store.TellRemoved(ctx, connectorID)
	}
	if err != nil {
		return err
	}
	ctx, allowed, err := im.asking(ctx, c, requestedBy, keyID)
	if err != nil {
		return err
	}
	if !allowed {
		return im.finish(ctx, c, connectors.ImportFailed, 0, connectors.ProblemSignIn)
	}
	srv, err := im.Store.Server(ctx, c.ServerID)
	if err != nil {
		return err
	}
	if srv.Kind == connectors.KindA2A {
		// An agent has no Skills extension: its skills are its card's.
		return im.finish(ctx, c, connectors.ImportFailed, 0, connectors.ProblemNoSkills)
	}
	e, problem := im.importEndpoint(ctx, srv, c)
	if problem != "" {
		return im.finish(ctx, c, connectors.ImportFailed, 0, problem)
	}
	listed, err := im.Remote.Skills(ctx, e)
	switch {
	case errors.Is(err, connectors.ErrNoSkills):
		return im.finish(ctx, c, connectors.ImportFailed, 0, connectors.ProblemNoSkills)
	case err != nil:
		return im.finish(ctx, c, connectors.ImportFailed, 0, connectors.ProblemUnavailable)
	}
	count, problem, err := im.importAll(ctx, c, e, listed)
	if err != nil {
		return err
	}
	if gone, err := im.removedMeanwhile(ctx, c.ID); gone || err != nil {
		return err
	}
	return im.finish(ctx, c, connectors.ImportDone, count, problem)
}

// asking is ctx as whoever asked for the import, as they are now, if they
// may still manage c's scope; an error is the queue's to retry. The import
// is the connector area's change that asked for it: a key that asked does
// no more than it may there, revoked nothing (ADR 0009).
func (im *Importer) asking(ctx context.Context, c connectors.Connector, requestedBy, keyID uuid.UUID) (context.Context, bool, error) {
	p, err := im.Callers.PrincipalOf(ctx, requestedBy, keyID)
	if err == nil {
		p, err = p.Doing(identity.ScopeConnectorWrite)
	}
	if identity.Refused(err) {
		return ctx, false, nil
	}
	if err != nil {
		return ctx, false, err
	}
	as := identity.WithPrincipal(ctx, p)
	err = im.scopes().Manages(as, p, c.Scope, c.OwnerID)
	if errors.Is(err, connectors.ErrForbidden) || errors.Is(err, connectors.ErrNotFound) || errors.Is(err, connectors.ErrInvalidInput) {
		return ctx, false, nil
	}
	return as, err == nil, err
}

// removedMeanwhile tells connector.removed again when the connector went
// while the import ran, so the assistant module removes what the import
// stored. The skills are another module's, so no foreign key or
// transaction holds them to the connector: the check runs after they are
// stored. A removal before it is seen here; one after it emits
// connector.removed itself, which the assistant module hears after that
// removal committed, so it finds the skills stored. Either way none
// outlives its connector. The removal is told, not done: the work role
// that imports may store skills but not delete them; the api role that
// hears the event may.
func (im *Importer) removedMeanwhile(ctx context.Context, connectorID uuid.UUID) (bool, error) {
	_, err := im.Store.Connector(ctx, connectorID)
	if !errors.Is(err, connectors.ErrNotFound) {
		return false, err
	}
	return true, im.Store.TellRemoved(ctx, connectorID)
}

// importEndpoint signs in for the connector's scope (importSide).
func (im *Importer) importEndpoint(ctx context.Context, srv connectors.Server, c connectors.Connector) (connectors.Endpoint, connectors.Problem) {
	if srv.Auth == connectors.AuthNone {
		return connectors.Endpoint{URL: srv.URL}, ""
	}
	side, owner, err := im.importSide(ctx, c)
	if err != nil {
		return connectors.Endpoint{}, connectors.ProblemNotConnected
	}
	e, err := im.Runtime.SignIn(ctx, srv, side, owner)
	switch {
	case errors.Is(err, connectors.ErrNotConnected):
		return connectors.Endpoint{}, connectors.ProblemNotConnected
	case err != nil:
		return connectors.Endpoint{}, connectors.ProblemUnavailable
	}
	return e, ""
}

// importSide is the side whose connection imports a connector's skills:
// the organization's for the organization's, a channel's as its runs
// would, a person's their own, and an assistant's its owner's side, so a
// person's assistant never reaches the organization's account.
func (im *Importer) importSide(ctx context.Context, c connectors.Connector) (connectors.Side, uuid.UUID, error) {
	switch c.Scope {
	case connectors.ScopeChannel:
		return connectors.SideChannel, c.OwnerID, nil
	case connectors.ScopePerson:
		return connectors.SidePerson, c.OwnerID, nil
	case connectors.ScopeAssistant:
		owner, err := im.scopes().OwnerOf(ctx, c.OwnerID)
		if err != nil {
			return "", uuid.UUID{}, err
		}
		if owner != nil {
			return connectors.SidePerson, *owner, nil
		}
	}
	return connectors.SideOrganization, uuid.UUID{}, nil
}

func (im *Importer) importAll(
	ctx context.Context, c connectors.Connector, e connectors.Endpoint, listed []connectors.RemoteSkill,
) (int, connectors.Problem, error) {
	var count int
	var first connectors.Problem
	for _, rs := range listed {
		files, problem := im.fetch(ctx, e, rs)
		if problem == "" {
			problem = imported(im.skills().Import(ctx, connectors.ImportedSkill{
				Scope: c.Scope, OwnerID: c.OwnerID, ConnectorID: c.ID, URI: rs.URI, Files: files,
			}))
		}
		switch {
		case problem == "":
			count++
		case problem == problemRetry:
			return 0, "", errors.New("connectors: store an imported skill")
		case first == "":
			first = problem
		}
	}
	return count, first, nil
}

// problemRetry marks a failure that is no skill's: the import runs again.
const problemRetry connectors.Problem = "retry"

// imported is the problem storing a skill had, if any.
func imported(err error) connectors.Problem {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, connectors.ErrConflict):
		return connectors.ProblemNameTaken
	case errors.Is(err, connectors.ErrInvalidInput):
		return connectors.ProblemInvalid
	default:
		return problemRetry
	}
}

// fetch reads a listed skill's files, each verified; the content is the
// server's and untrusted. A skill too large, generated, or whose files
// do not match the listing is left out with its problem.
func (im *Importer) fetch(ctx context.Context, e connectors.Endpoint, rs connectors.RemoteSkill) ([]connectors.SkillFile, connectors.Problem) {
	root, ok := strings.CutSuffix(rs.URI, "/SKILL.md")
	maxFiles, maxSize := im.skills().Bounds()
	switch {
	case rs.Dynamic:
		return nil, connectors.ProblemDynamic
	case !ok || path.Base(root) != rs.Frontmatter["name"]:
		return nil, connectors.ProblemInvalid
	case len(rs.Files) > maxFiles || listedSize(rs.Files) > maxSize:
		return nil, connectors.ProblemTooLarge
	}
	files := make([]connectors.SkillFile, len(rs.Files))
	uris := make([]string, len(rs.Files))
	for i, f := range rs.Files {
		rel, ok := strings.CutPrefix(f.URI, root+"/")
		if !ok || rel == "" {
			return nil, connectors.ProblemInvalid
		}
		files[i].Path, uris[i] = rel, f.URI
	}
	contents, err := im.Remote.Read(ctx, e, uris)
	if err != nil || len(contents) != len(files) {
		return nil, connectors.ProblemUnavailable
	}
	for i, f := range rs.Files {
		if int64(len(contents[i])) != f.Size || digestOf(contents[i]) != f.Digest {
			return nil, connectors.ProblemVerification
		}
		files[i].Content = contents[i]
	}
	if !im.sameFrontmatter(files, rs.Frontmatter) {
		return nil, connectors.ProblemVerification
	}
	return files, ""
}

func listedSize(files []connectors.RemoteFile) int64 {
	var n int64
	for _, f := range files {
		n += max(f.Size, 0)
	}
	return n
}

func digestOf(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// sameFrontmatter compares SKILL.md's frontmatter field by field with the
// listing's, as JSON, so what someone approves from the listing is what
// the model reads.
func (im *Importer) sameFrontmatter(files []connectors.SkillFile, listed map[string]any) bool {
	for _, f := range files {
		if f.Path != "SKILL.md" {
			continue
		}
		front, err := im.skills().Frontmatter(f.Content)
		if err != nil {
			return false
		}
		a, errA := json.Marshal(normalized(front), json.Deterministic(true))
		b, errB := json.Marshal(normalized(listed), json.Deterministic(true))
		return errA == nil && errB == nil && bytes.Equal(a, b)
	}
	return false
}

// normalized is v as JSON reads it back, so YAML's integers and JSON's
// numbers compare alike.
func normalized(v map[string]any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

// finish records how an import went on the connector, tells whoever
// manages it and audits it.
func (im *Importer) finish(ctx context.Context, c connectors.Connector, state connectors.ImportState, count int, problem connectors.Problem) error {
	at := im.Now()
	i := connectors.Import{State: state, Count: count, Problem: problem, At: &at}
	topics, err := im.scopes().Audience(ctx, c.Scope, c.OwnerID)
	if err != nil {
		return err
	}
	ev := connectors.Event{Type: connectors.ConnectorUpdated, ID: c.ID, Scope: string(c.Scope), OwnerID: c.OwnerID, Topics: topics}
	if err := im.Store.SetImport(ctx, c.ID, i, ev); err != nil && !errors.Is(err, connectors.ErrNotFound) {
		return err
	}
	p, _ := identity.PrincipalFrom(ctx)
	outcome := audit.OutcomeSuccess
	if state == connectors.ImportFailed {
		outcome = audit.OutcomeFailure
	}
	im.Audit.Record(ctx, audit.Entry{
		Action: audit.ConnectorSkillsImported, Target: "connectors/" + c.ID.String(), Actor: p.UserID, KeyID: p.KeyID, Outcome: outcome,
		Details: map[string]string{"server": c.ServerID.String(), "count": strconv.Itoa(count), "problem": string(problem)},
	})
	return nil
}

// importTimeout bounds one import: listing, reading and storing.
const importTimeout = 5 * time.Minute

// Timeout is the longest an import job runs.
func (im *Importer) Timeout() time.Duration { return importTimeout }

// Abandon marks an import that will not run again as failed; when its
// connector went, its removal is told again (removedMeanwhile).
func (im *Importer) Abandon(ctx context.Context, connectorID uuid.UUID) error {
	c, err := im.Store.Connector(ctx, connectorID)
	if errors.Is(err, connectors.ErrNotFound) {
		return im.Store.TellRemoved(ctx, connectorID)
	}
	if err != nil {
		return err
	}
	return im.finish(ctx, c, connectors.ImportFailed, 0, connectors.ProblemUnavailable)
}

// scopes and skills are the assistant module's (Ports).
func (im *Importer) scopes() connectors.Scopes { return im.Scopes }

func (im *Importer) skills() connectors.Skills { return im.Skills }
