// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type Definition,
  type FieldSchema,
  type WorkflowNode,
  fieldsOf,
  holdsSteps,
  kindOf,
} from '../editor';
import type { WorkflowKind } from '../queries';

// A workflow as a file: its name and definition, as createWorkflow takes
// them, to look at, to keep or to import as a new workflow. What a
// definition never holds (a webhook's own address, its signing secret, who
// acts) stays in the workspace; the URLs its steps call are in it.

/** What the file holds. */
export interface WorkflowFile {
  name: string;
  definition: Definition;
}

/** The largest file read: what createWorkflow takes. */
export const maxWorkflowFile = 294_912;

/** The file of w: indented, since people read it. */
export function writeWorkflowFile({ name, definition }: WorkflowFile): {
  content: Blob;
  name: string;
} {
  const slug = name.replace(/[^\p{L}\p{N}]+/gu, '-').replace(/^-|-$/g, '') || 'workflow';
  const text = `${JSON.stringify({ name, definition }, null, 2)}\n`;
  return { content: new Blob([text], { type: 'application/json' }), name: `${slug}.json` };
}

type Fields = Record<string, unknown>;

const isObject = (v: unknown): v is Fields =>
  v !== null && typeof v === 'object' && !Array.isArray(v);

/** How deep a file's values may lie in each other. The server takes steps
 * four levels deep; the rest is room for what a step's fields hold. */
const maxDepth = 40;

const within = (v: unknown, depth: number): boolean =>
  v === null ||
  typeof v !== 'object' ||
  (depth > 0 && Object.values(v).every((inner) => within(inner, depth - 1)));

/** Whether v is of the type the catalog gives a field, with all it holds:
 * the form that shows it takes no other. Whether the value is a good one
 * is the server's to say (validateWorkflow). */
function fits(v: unknown, schema: FieldSchema): boolean {
  switch (schema.type) {
    case 'string':
      return typeof v === 'string';
    case 'integer':
    case 'number':
      return typeof v === 'number';
    case 'boolean':
      return typeof v === 'boolean';
    case 'array':
      return Array.isArray(v) && v.every((item) => fits(item, schema.items ?? {}));
    case 'object':
      return isObject(v) && fitsFields(v, schema);
    default:
      return true;
  }
}

const fitsFields = (v: Fields, { required = [], properties, additionalProperties }: FieldSchema) =>
  required.every((name) => v[name] !== undefined) &&
  Object.entries(v).every(([name, value]) => {
    const rest = typeof additionalProperties === 'object' ? additionalProperties : {};
    return fits(value, properties?.[name] ?? rest);
  });

/** Whether v is a trigger or a step the builder can show, with the steps
 * it holds. A kind this workspace does not have is shown as it is. */
function isNode(v: unknown, role: WorkflowKind['role'], kinds: readonly WorkflowKind[]): boolean {
  if (!isObject(v) || typeof v.kind !== 'string') return false;
  if (role === 'step' && typeof v.id !== 'string') return false;
  const kind = kindOf(kinds, v.kind, role);
  return (kind ? fieldsOf(kind) : []).every((field) => {
    const value = v[field.name];
    if (value === undefined) return true;
    if (!fits(value, field.schema)) return false;
    if (!holdsSteps(field)) return true;
    const lists =
      field.control === 'branches' ? (value as WorkflowNode[]).map((b) => b.steps) : [value];
    return lists.every((steps) => isSteps(steps, kinds));
  });
}

const isSteps = (v: unknown, kinds: readonly WorkflowKind[]): boolean =>
  Array.isArray(v) && v.every((step) => isNode(step, 'step', kinds));

/** The workflow in text, by the catalog's kinds; undefined when it is no
 * workflow's file. */
export function readWorkflowFile(
  text: string,
  kinds: readonly WorkflowKind[],
): WorkflowFile | undefined {
  let read: unknown;
  try {
    read = JSON.parse(text);
  } catch {
    return undefined;
  }
  if (!within(read, maxDepth) || !isObject(read)) return undefined;
  const { name, definition } = read;
  if (typeof name !== 'string' || !isObject(definition)) return undefined;
  const { trigger, steps } = definition;
  if (!isNode(trigger, 'trigger', kinds) || !isSteps(steps, kinds)) return undefined;
  return { name, definition: { trigger, steps } as Definition };
}
