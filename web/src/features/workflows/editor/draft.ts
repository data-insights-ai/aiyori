// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import type { WorkflowKind } from '../queries';
import { type Result, kindOf, resultsOf } from './catalog';

// A definition while it is edited: every change makes a new one, so the
// page sends what it shows. A place in it is a path of field names and
// indexes (['steps', 2, 'then', 0]); validateWorkflow names the same
// place as a JSON pointer into the request (/definition/steps/2/then/0).

export type Definition = components['schemas']['WorkflowDefinition'];
export type WorkflowNode = components['schemas']['WorkflowNode'];
export type Path = readonly (string | number)[];

/** A path as validateWorkflow's problems name it. */
export const pointer = (path: Path) => ['/definition', ...path].join('/');

export function at(value: unknown, path: Path): unknown {
  let here = value;
  for (const part of path) {
    if (here === null || typeof here !== 'object') return undefined;
    here = (here as Record<string | number, unknown>)[part];
  }
  return here;
}

/** The value with `next` at `path`; undefined leaves a field out. */
export function setAt<T>(value: T, path: Path, next: unknown): T {
  const [head, ...rest] = path;
  if (head === undefined) return next as T;
  const child = rest.length === 0 ? next : setAt(at(value, [head]), rest, next);
  if (Array.isArray(value)) {
    const copy: unknown[] = [...value];
    copy[head as number] = child;
    return copy as T;
  }
  // A field keeps its place among the others; undefined takes it out.
  const entries: [string, unknown][] = Object.entries(value ?? {});
  const kept = entries.some(([k]) => k === head)
    ? entries.map(([k, v]): [string, unknown] => [k, k === head ? child : v])
    : [...entries, [String(head), child]];
  return Object.fromEntries(kept.filter(([, v]) => v !== undefined)) as T;
}

const listAt = (def: Definition, list: Path) => (at(def, list) as WorkflowNode[] | undefined) ?? [];

/** Moves the step at `index` of the list by `delta` places. */
export function moveStep(def: Definition, list: Path, index: number, delta: -1 | 1): Definition {
  const steps = [...listAt(def, list)];
  const target = index + delta;
  const [step] = steps.splice(index, 1);
  if (!step || target < 0 || target > steps.length) return def;
  steps.splice(target, 0, step);
  return setAt(def, list, steps);
}

/** Removes a step; a nested list left empty is left out, as an optional
 * branch without steps is absent. */
export function removeStep(def: Definition, list: Path, index: number): Definition {
  const steps = listAt(def, list).filter((_, i) => i !== index);
  return setAt(def, list, steps.length === 0 && list.length > 1 ? undefined : steps);
}

/** Every step id the definition holds, at any depth. */
export function stepIds(value: unknown, out = new Set<string>()): Set<string> {
  if (Array.isArray(value)) {
    for (const v of value) stepIds(v, out);
  } else if (value !== null && typeof value === 'object') {
    const node = value as Record<string, unknown>;
    if (typeof node.id === 'string' && typeof node.kind === 'string') out.add(node.id);
    for (const v of Object.values(node)) stepIds(v, out);
  }
  return out;
}

/** An id no step has yet, after the kind: post, post_2, … */
export function newId(def: Definition, kind: string): string {
  const cleaned = kind.toLowerCase().replace(/[^a-z0-9_]/g, '_');
  const base = /^[a-z]/.test(cleaned) ? cleaned.slice(0, 36) : 'step';
  const taken = stepIds(def);
  if (!taken.has(base)) return base;
  let n = 2;
  while (taken.has(`${base}_${String(n)}`)) n++;
  return `${base}_${String(n)}`;
}

/** Appends a new step of `kind` to the list at `list`. */
export function addStep(def: Definition, list: Path, kind: string): Definition {
  return setAt(def, list, [...listAt(def, list), { id: newId(def, kind), kind }]);
}

/** A value the trigger or an earlier step gives: `ref` goes between
 * double braces, `step` is the step's id (absent for the trigger). */
export interface Reference extends Result {
  ref: string;
  step?: string;
}

/**
 * The values a step at `path` may read, as validateWorkflow allows them:
 * the trigger's, and those of the steps before it in its list and in the
 * lists around it. A step inside a branch gives nothing outside it.
 */
export function referencesAt(
  def: Definition,
  kinds: readonly WorkflowKind[],
  path: Path,
): Reference[] {
  const trigger = kindOf(kinds, def.trigger.kind, 'trigger');
  const out: Reference[] = resultsOf(trigger).map((r) => ({ ...r, ref: `trigger.${r.name}` }));
  let parent: unknown = def;
  for (let i = 0; i + 1 < path.length; i += 2) {
    const list = at(parent, [path[i] ?? '']);
    const index = Number(path[i + 1]);
    if (!Array.isArray(list)) break;
    for (const step of (list as WorkflowNode[]).slice(0, index)) {
      if (typeof step.id !== 'string') continue;
      const id = step.id;
      for (const r of resultsOf(kindOf(kinds, step.kind, 'step')))
        out.push({ ...r, ref: `steps.${id}.${r.name}`, step: id });
    }
    parent = list[index];
  }
  return out;
}
