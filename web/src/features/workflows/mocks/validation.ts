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

/**
 * The problems the editor shows on its fields, as validateWorkflow finds
 * them, with the server's codes and messages: a workspace workflow
 * without its label, a kind the catalog lacks
 * or the policy does not allow, a field that is needed and absent, at
 * every depth. The server checks more (values, references, ids); the
 * mock checks only these.
 */
export function mockProblems(body: WorkflowRequest): WorkflowProblem[] {
  const problems: WorkflowProblem[] = [];
  const allowed = mockAllowance().stepKinds;
  const startedByAPerson = ['command', 'form'].includes(body.definition.trigger.kind);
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
    if (n.kind === 'tell' && !startedByAPerson)
      problems.push({
        path: `${path}/kind`,
        code: 'starterTrigger',
        message:
          "goes with a command or a form as the trigger: no person starts this workflow's runs",
      });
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
