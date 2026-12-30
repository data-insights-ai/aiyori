// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { WorkflowKind } from '../queries';

// The catalog (listWorkflowKinds) read as forms: each kind's fields in
// the catalog's order with the control that edits them, and the values
// it gives later steps. Nothing here names a kind, so a new kind needs no
// change; a field whose type the editor does not know is kept as it is.

/** The controls the editor has, by the catalog's x-field-type; the
 * others fall back on the field's JSON Schema type. */
export type Control =
  | 'text'
  | 'number'
  | 'boolean'
  | 'choice'
  | 'times'
  | 'timeOfDay'
  | 'weekdays'
  | 'timeZone'
  | 'words'
  | 'pattern'
  | 'command'
  | 'labels'
  | 'place'
  | 'person'
  | 'people'
  | 'agent'
  | 'comparisons'
  | 'steps'
  | 'url'
  | 'fields'
  | 'dataSet'
  | 'cells'
  | 'branches'
  | 'message'
  | 'entry'
  | 'document'
  | 'workflow'
  | 'connector'
  | 'unknown';

const controls = new Set<string>([
  'text',
  'number',
  'boolean',
  'choice',
  'times',
  'timeOfDay',
  'weekdays',
  'timeZone',
  'words',
  'pattern',
  'command',
  'labels',
  'place',
  'person',
  'people',
  'agent',
  'comparisons',
  'steps',
  'url',
  'fields',
  'dataSet',
  'cells',
  'branches',
  'message',
  'entry',
  'document',
  'workflow',
  'connector',
]);

/** A field's JSON Schema, as far as the editor reads it. */
export interface FieldSchema {
  type?: string;
  enum?: string[];
  minimum?: number;
  maximum?: number;
  maxLength?: number;
  maxItems?: number;
  maxProperties?: number;
  additionalProperties?: FieldSchema | boolean;
  description?: string;
  items?: FieldSchema;
  required?: string[];
  properties?: Record<string, FieldSchema>;
  'x-field-type'?: string;
  'x-order'?: number;
  /** The one scope of workflow that may set the field; any without. */
  'x-scope'?: string;
}

export interface Field {
  name: string;
  control: Control;
  required: boolean;
  schema: FieldSchema;
}

/** The control for a schema: its x-field-type, else what its JSON type
 * allows, else none (kept as it is, shown read-only). */
export function controlOf(s: FieldSchema): Control {
  const named = s['x-field-type'];
  // A field type this release does not know may hold anything its JSON
  // type allows; it is kept as it is, never edited as a plain value.
  if (named !== undefined) return controls.has(named) ? (named as Control) : 'unknown';
  if (s.type === 'string') return s.enum ? 'choice' : 'text';
  if (s.type === 'integer' || s.type === 'number') return 'number';
  if (s.type === 'boolean') return 'boolean';
  if (s.type === 'array' && s.items?.type === 'string') return 'labels';
  return 'unknown';
}

interface ObjectSchema {
  required?: string[];
  properties?: Record<string, FieldSchema>;
}

/** Whether a workflow of `scope` may set the field: the server refuses a
 * field another scope alone may set (x-scope), so a form leaves it out,
 * and a value set already shows as kept, with its problem. */
export const offeredIn = (f: Field, scope: 'channel' | 'workspace' | 'person') =>
  f.schema['x-scope'] === undefined || f.schema['x-scope'] === scope;

/** A kind's fields but `kind`, in the catalog's order. */
export function fieldsOf(kind: WorkflowKind): Field[] {
  const schema = kind.fields as ObjectSchema;
  const required = new Set(schema.required ?? []);
  return Object.entries(schema.properties ?? {})
    .filter(([name]) => name !== 'kind')
    .sort(([, a], [, b]) => (a['x-order'] ?? 1000) - (b['x-order'] ?? 1000))
    .map(([name, s]) => ({ name, control: controlOf(s), required: required.has(name), schema: s }));
}

/** A value a kind gives later steps: its name and type (x-value-type),
 * and the values a choice takes when the kind fixes them. */
export interface Result {
  name: string;
  type: string;
  values?: string[];
}

export function resultsOf(kind: WorkflowKind | undefined): Result[] {
  const props = (
    kind?.results as { properties?: Record<string, Record<string, unknown>> } | undefined
  )?.properties;
  return Object.entries(props ?? {}).map(([name, r]) => ({
    name,
    type: typeof r['x-value-type'] === 'string' ? r['x-value-type'] : 'text',
    ...(Array.isArray(r.enum) ? { values: r.enum as string[] } : {}),
  }));
}

/** The kind of a role by name; undefined for one this catalog lacks. */
export function kindOf(
  kinds: readonly WorkflowKind[],
  name: string,
  role: WorkflowKind['role'],
): WorkflowKind | undefined {
  return kinds.find((k) => k.kind === name && k.role === role);
}

/** Whether a field holds steps: a list of them (a condition's then, the
 * steps that recover) or a parallel step's branches, each a list. */
export const holdsSteps = (f: Field) => f.control === 'steps' || f.control === 'branches';
