// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import kindsJson from './kinds.json';
import { mockAllowance } from './policy';

type WorkflowKind = components['schemas']['WorkflowKind'];
type WorkflowNode = components['schemas']['WorkflowNode'];
type WorkflowProblem = components['schemas']['WorkflowProblem'];
type WorkflowRequest = components['schemas']['WorkflowRequest'];

/** The catalog as the server gives it; a Go test keeps the copy equal
 * (httpapi, TestTheWebMockServesTheCatalog). */
export const mockKinds = kindsJson as WorkflowKind[];

interface Schema {
  required?: string[];
  properties?: Record<string, { 'x-field-type'?: string }>;
}

/** A post needs its text unless it posts the webhook's message. */
const postWithoutText = (n: WorkflowNode) =>
  n.kind === 'post' && n.message !== 'webhook' && (n.text === undefined || n.text === '');

/** The fields a node needs and lacks. */
function needed(n: WorkflowNode, schema: Schema, role: WorkflowKind['role']): string[] {
  const out = (schema.required ?? []).filter((name) => n[name] === undefined || n[name] === '');
  if (role === 'step' && postWithoutText(n)) out.push('text');
  return out;
}

const schemaOf = (kind: string, role: WorkflowKind['role']) =>
  mockKinds.find((k) => k.kind === kind && k.role === role)?.fields as Schema | undefined;

const topStep = /^\/definition\/steps\/\d+$/;

/**
 * The rules of who a run answers, for each node in order once the steps
 * inside it were checked (checkCommand and checkAnswer in everywhere.go,
 * tellKind in activity.go): what goes only with a command that works
 * everywhere, a post that answers it after nothing but calls, and a tell
 * only where a person started the run, after that answer.
 */
function answering(trigger: WorkflowNode) {
  const startedByAPerson = ['command', 'form'].includes(trigger.kind);
  const everywhere = trigger.kind === 'command' && trigger.everywhere === true;
  let pastCalls = false;
  let answered = false;
  const everywhereAlone = (path: string): WorkflowProblem => ({
    path,
    code: 'everywhereCommand',
    message: 'goes only with a command that works in every channel',
  });
  const post = (path: string): WorkflowProblem[] => {
    if (!everywhere) return [everywhereAlone(`${path}/answer`)];
    if (!topStep.test(path) || pastCalls)
      return [
        {
          path: `${path}/answer`,
          code: 'answerFirst',
          message: 'answers the command only at the top, after nothing but calls',
        },
      ];
    answered = true;
    return [];
  };
  const tell = (path: string): WorkflowProblem[] => {
    if (!startedByAPerson)
      return [
        {
          path: `${path}/kind`,
          code: 'starterTrigger',
          message:
            "goes with a command or a form as the trigger: no person starts this workflow's runs",
        },
      ];
    if (!everywhere || answered) return [];
    return [
      {
        path: `${path}/kind`,
        code: 'afterAnswer',
        message: 'in a command that works everywhere, goes after the post that answers it',
      },
    ];
  };
  return (path: string, n: WorkflowNode): WorkflowProblem[] => {
    if (n === trigger)
      return n.kind === 'command' && n.visibility !== undefined && !everywhere
        ? [everywhereAlone(`${path}/visibility`)]
        : [];
    const found =
      n.kind === 'tell' ? tell(path) : n.kind === 'post' && n.answer === true ? post(path) : [];
    if (topStep.test(path) && n.kind !== 'call') pastCalls = true;
    return found;
  };
}

/**
 * The problems the editor shows on its fields, as validateWorkflow finds
 * them, with the server's codes and messages: a workspace workflow
 * without its label, a kind the catalog lacks or the policy does not
 * allow, a field that is needed and absent, at every depth, a place not
 * chosen yet, and who a run answers (answering). The server checks more
 * (values, references, ids); the mock checks only these.
 */
export function mockProblems(body: WorkflowRequest): WorkflowProblem[] {
  const problems: WorkflowProblem[] = [];
  const allowed = mockAllowance().stepKinds;
  const answers = answering(body.definition.trigger);
  const node = (path: string, n: WorkflowNode, role: WorkflowKind['role']) => {
    const schema = schemaOf(n.kind, role);
    if (!schema) {
      problems.push({
        path: `${path}/kind`,
        code: role === 'step' ? 'stepKind' : 'triggerKind',
        message: `a ${role} kind of listWorkflowKinds`,
      });
      return;
    }
    if (role === 'step' && allowed && !allowed.includes(n.kind))
      problems.push({
        path: `${path}/kind`,
        code: 'stepNotAllowed',
        message: "a step kind the workspace's policy allows",
      });
    for (const name of needed(n, schema, role))
      problems.push({ path: `${path}/${name}`, code: 'needed', message: 'is needed' });
    for (const [name, field] of Object.entries(schema.properties ?? {})) {
      const value = n[name];
      if (field['x-field-type'] === 'steps' && Array.isArray(value))
        steps(`${path}/${name}`, value as WorkflowNode[]);
    }
    if (n.place === '')
      problems.push({ path: `${path}/place`, code: 'targetId', message: 'an id' });
    problems.push(...answers(path, n));
  };
  const steps = (path: string, list: WorkflowNode[]) => {
    if (list.length === 0)
      problems.push({ path, code: 'steps', message: 'a list of at least one step' });
    list.forEach((s, i) => {
      node(`${path}/${String(i)}`, s, 'step');
    });
  };
  if (body.scope === 'workspace' && !body.labelId)
    problems.push({ path: '/labelId', code: 'label', message: 'a label of the workspace' });
  node('/definition/trigger', body.definition.trigger, 'trigger');
  steps('/definition/steps', body.definition.steps);
  return problems;
}
