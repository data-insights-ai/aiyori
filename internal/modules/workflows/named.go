// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

// What a version names: its places, people and assistants, checked as
// its writer, and who pays its agent steps.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// checkNamed checks the ids a definition names against the workspace, as
// the caller: each place a channel they read and not encrypted, each
// person a person, each assistant an enabled assistant.
func (s *Service) checkNamed(ctx context.Context, r Request, c definition.Checked) ([]Problem, error) {
	var out []Problem
	for _, n := range c.Places {
		ch, err := s.p.Chat.Channel(ctx, n.ID)
		switch {
		case chat.Unreadable(err):
			out = append(out, problem("/definition"+n.Path, definition.CodePlaceUnreadable, nil))
		case err != nil:
			return nil, err
		case ch.Encrypted:
			out = append(out, problem("/definition"+n.Path, definition.CodePlaceEncrypted, nil))
		}
	}
	accounts, err := s.checkAccounts(ctx, r, c)
	if err != nil {
		return nil, err
	}
	polls, err := s.checkPolls(ctx, c)
	if err != nil {
		return nil, err
	}
	sets, err := s.checkDataSets(ctx, c)
	if err != nil {
		return nil, err
	}
	docs, err := s.checkDocuments(ctx, r, c)
	return slices.Concat(out, accounts, polls, sets, docs), err
}

// checkPolls refuses a poll step to a writer the workspace does not let
// post polls: the workflow posts them for its owner, with the owner's
// rights (docs/explanation/workflows.md, "Identity").
func (s *Service) checkPolls(ctx context.Context, c definition.Checked) ([]Problem, error) {
	var steps []definition.StepKind
	for _, k := range c.StepKinds {
		if k.Kind == "poll" {
			steps = append(steps, k)
		}
	}
	if len(steps) == 0 {
		return nil, nil
	}
	err := s.p.Chat.MayCreatePolls(ctx)
	if errors.Is(err, chat.ErrForbidden) {
		out := make([]Problem, len(steps))
		for i, k := range steps {
			out[i] = problem("/definition"+k.Path, definition.CodePollsNotAllowed, nil)
		}
		return out, nil
	}
	return nil, err
}

// Documents tells who creates documents; the documents module answers it.
type Documents interface {
	MayCreate(ctx context.Context, channelID uuid.UUID) (bool, error)
	// ChannelDocument is documents.ErrNotFound while the channel has none.
	ChannelDocument(ctx context.Context, channelID uuid.UUID) (documents.Document, error)
}

// checkDocuments refuses a step that creates a document to a writer the
// workspace does not let create one there: the workflow creates it for its
// owner, as it posts a poll (checkPolls). A channel that does not exist yet
// is the writer's own, and a workspace workflow is an admin's.
func (s *Service) checkDocuments(ctx context.Context, r Request, c definition.Checked) ([]Problem, error) {
	var out []Problem
	for _, d := range c.Documents {
		if d.Place == (uuid.UUID{}) {
			d.Place = r.ChannelID
		}
		if s.p.Documents == nil || d.Place == (uuid.UUID{}) {
			continue
		}
		may, err := s.mayWriteDocument(ctx, d)
		if err != nil {
			return nil, err
		}
		if !may {
			out = append(out, problem("/definition"+d.Path, definition.CodeDocsNotAllowed, nil))
		}
	}
	return out, nil
}

// mayWriteDocument says yes also for a channel the writer does not read:
// checkNamed refuses that one.
func (s *Service) mayWriteDocument(ctx context.Context, d definition.NewDocument) (bool, error) {
	if d.Channel {
		_, err := s.p.Documents.ChannelDocument(ctx, d.Place)
		if err == nil || chat.Unreadable(err) {
			return true, nil
		}
		if !errors.Is(err, documents.ErrNotFound) {
			return false, err
		}
	}
	may, err := s.p.Documents.MayCreate(ctx, d.Place)
	if chat.Unreadable(err) {
		return true, nil
	}
	return may, err
}

// checkAccounts checks the people and agents a definition names.
func (s *Service) checkAccounts(ctx context.Context, r Request, c definition.Checked) ([]Problem, error) {
	ids := make([]uuid.UUID, 0, len(c.People)+len(c.Assistants))
	for _, n := range slices.Concat(c.People, c.Assistants) {
		ids = append(ids, n.ID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	kinds, err := s.p.Accounts.Kinds(ctx, ids)
	if err != nil {
		return nil, err
	}
	active, err := s.p.Accounts.ActiveOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out, err := s.checkAgents(ctx, r, c.Assistants, kinds, active)
	if err != nil {
		return nil, err
	}
	for _, n := range c.People {
		if kinds[n.ID] != identity.KindPerson {
			out = append(out, problem("/definition"+n.Path, definition.CodePerson, nil))
		}
	}
	return out, nil
}

// places are the workflow's channel, if it has one, and the places the definition
// writes, each once.
func places(channelID uuid.UUID, c definition.Checked) []uuid.UUID {
	out := []uuid.UUID{}
	if channelID != (uuid.UUID{}) {
		out = append(out, channelID)
	}
	for _, n := range c.Places {
		if !slices.Contains(out, n.ID) {
			out = append(out, n.ID)
		}
	}
	return out
}

// payers are the run's channel's side for each agent step, whichever
// place it acts in (docs/explanation/workflows.md, "Billing"; billing.ResolvePayer decides the
// same for a channel's workflow).
func payers(channelID uuid.UUID, c definition.Checked) []Payer {
	out := make([]Payer, 0, len(c.AgentSteps))
	for _, st := range c.AgentSteps {
		out = append(out, Payer{StepID: st.ID, Side: SideChannel, ChannelID: channelID})
	}
	return out
}

// Connectors says whether a step may call a connector's tool, and ends
// the calls of a workflow that is deleted; the connectors module answers
// it, checking no caller.
type Connectors interface {
	CheckCall(ctx context.Context, r connectors.Run, serverID uuid.UUID, tool string) (connectors.CallProblem, error)
	EndCalls(ctx context.Context, workflowID uuid.UUID) error
}

// checkTools checks each connector step's connector and tool where the
// workflow runs: with its channel's connectors, a person's own workflow
// with theirs.
func (s *Service) checkTools(ctx context.Context, r Request, c definition.Checked) ([]Problem, error) {
	var out []Problem
	for _, t := range c.Tools {
		run := connectors.Run{}
		switch r.Scope {
		case ScopeChannel:
			run.ChannelID = r.ChannelID
		case ScopePerson:
			p, err := identity.PrincipalFrom(ctx)
			if err != nil {
				return nil, err
			}
			run.PersonID = p.UserID
		}
		found := connectors.CallNoConnector
		if s.p.Connectors != nil {
			var err error
			if found, err = s.p.Connectors.CheckCall(ctx, run, t.ConnectorID, t.Name); err != nil {
				return nil, err
			}
		}
		switch found {
		case connectors.CallNoConnector:
			out = append(out, problem("/definition"+t.Path+"/connectorId", definition.CodeConnector, nil))
		case connectors.CallNoTool:
			out = append(out, problem("/definition"+t.Path+"/tool", definition.CodeTool, nil))
		}
	}
	return out, nil
}

// checkDataSets checks as the caller that the steps may fill what they
// name.
func (s *Service) checkDataSets(ctx context.Context, c definition.Checked) ([]Problem, error) {
	var out []Problem
	for _, d := range c.DataSets {
		if s.p.DataSets == nil {
			out = append(out, problem("/definition"+d.Path+"/dataSet", definition.CodeDataSet, nil))
			continue
		}
		err := s.p.DataSets.CheckFill(ctx, d.ID, d.Columns)
		switch {
		case err == nil:
		case errors.Is(err, datasets.ErrInvalidInput):
			out = append(out, problem("/definition"+d.Path+"/cells", definition.CodeDataSetCells, nil))
		case refusedFill(err):
			out = append(out, problem("/definition"+d.Path+"/dataSet", definition.CodeDataSet, nil))
		default:
			return nil, err
		}
	}
	return out, nil
}

func refusedFill(err error) bool {
	return errors.Is(err, datasets.ErrNotFound) || errors.Is(err, datasets.ErrForbidden) || errors.Is(err, datasets.ErrConflict) ||
		chat.Unreadable(err) || errors.Is(err, chat.ErrForbidden) || errors.Is(err, chat.ErrArchived) || errors.Is(err, chat.ErrConflict) ||
		identity.Refused(err)
}

// unowned refuses a data set in a workspace workflow: each row keeps whose
// rights wrote it, and that workflow has no owner.
func unowned(scope Scope, c definition.Checked) []Problem {
	if scope != ScopeWorkspace {
		return nil
	}
	var out []Problem
	for _, d := range c.DataSets {
		out = append(out, problem("/definition"+d.Path+"/dataSet", definition.CodeDataSet, nil))
	}
	return out
}

// DataSets checks and connects what a workflow's dataset steps fill; the
// datasets module answers it.
type DataSets interface {
	// CheckFill checks that the caller may fill these columns of a data
	// set: datasets.ErrInvalidInput for the columns, another refusal for
	// the data set itself.
	CheckFill(ctx context.Context, id uuid.UUID, columns []string) error
	// Connect makes a workflow the caller saved fill exactly these data
	// sets; Disconnect ends it with the workflow.
	Connect(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID) error
	Disconnect(ctx context.Context, workflowID uuid.UUID) error
}

// connected runs save, the caller's save of w over before (zero for a new
// one), and makes it fill what its definition names, where a new version
// does or did name any: both or neither, so no workflow is left that fills
// nothing. A new owner has not agreed to who reads what it writes.
func (s *Service) connected(ctx context.Context, before, w Workflow, save func(ctx context.Context) error) error {
	ids := dataSetsOf(w.Definition)
	same := before.Version == w.Version && before.OwnerID == w.OwnerID
	if s.p.DataSets == nil || same || len(ids) == 0 && len(dataSetsOf(before.Definition)) == 0 {
		return save(ctx)
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context) error {
		if err := save(ctx); err != nil {
			return err
		}
		return s.p.DataSets.Connect(ctx, w.ID, ids)
	})
}

func dataSetsOf(def []byte) []uuid.UUID {
	if len(def) == 0 {
		return nil
	}
	var out []uuid.UUID
	for _, d := range definition.Check(def).DataSets {
		out = append(out, d.ID)
	}
	return out
}

// BuiltInUpkeep keeps its channel's record and document up to date
// (docs/explanation/documents-and-polls.md, "Upkeep").
const BuiltInUpkeep = "upkeep"

// mayChange refuses ch to who does not manage w (manage says why), and a
// person's change of what a built-in workflow is: they switch it on and
// off, and what ships it sets the rest.
func mayChange(w Workflow, ch Change, manage error) error {
	if manage != nil {
		return manage
	}
	if w.BuiltIn != "" && !ch.BuiltIn && (ch.Name != nil || ch.Definition != nil || ch.Autonomy != nil) {
		return fmt.Errorf("%w: a built-in workflow is switched on and off; its settings are its own operation's (setChannelUpkeep)", ErrInvalidInput)
	}
	return nil
}

// Agents tell what service accounts are: an agent that runs outside, a
// workflow's or a system account. The invocations module answers it;
// without it no step asks an agent outside.
type Agents interface {
	DescribeServices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Described, error)
}

// checkAgents checks that each agent step's agent is an enabled agent: an
// assistant, or a service account that is an agent of a person or the
// organization, which no built-in workflow asks. Whether the workflow's owner may ask it in the step's
// place is decided when the step runs, as membership and rules change.
func (s *Service) checkAgents(
	ctx context.Context, r Request, named []definition.Named, kinds map[uuid.UUID]identity.Kind, active []uuid.UUID,
) ([]Problem, error) {
	var services []uuid.UUID
	for _, n := range named {
		if kinds[n.ID] == identity.KindService {
			services = append(services, n.ID)
		}
	}
	var described map[uuid.UUID]identity.Described
	if len(services) > 0 && s.p.Agents != nil && r.BuiltIn == "" {
		var err error
		if described, err = s.p.Agents.DescribeServices(ctx, services); err != nil {
			return nil, err
		}
	}
	var out []Problem
	for _, n := range named {
		agent := kinds[n.ID] == identity.KindAssistant || described[n.ID].Party == identity.PartyAgent
		if !agent || !slices.Contains(active, n.ID) {
			out = append(out, problem("/definition"+n.Path, definition.CodeAgent, nil))
		}
	}
	return out, nil
}

// paidSteps are the agent steps somebody pays for: not those that ask an
// agent that runs outside.
func (s *Service) paidSteps(ctx context.Context, steps []definition.AgentStep) ([]definition.AgentStep, error) {
	if len(steps) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(steps))
	for i, st := range steps {
		ids[i] = st.AgentID
	}
	kinds, err := s.p.Accounts.Kinds(ctx, ids)
	return slices.DeleteFunc(slices.Clone(steps), func(st definition.AgentStep) bool {
		return kinds[st.AgentID] == identity.KindService
	}), err
}
