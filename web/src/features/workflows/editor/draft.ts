// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import type { WorkflowKind } from '../queries';
import { type Field, type Result, fieldsOf, holdsSteps, kindOf, resultsOf } from './catalog';

// A definition while it is edited: every change makes a new one, so the
// page sends what it shows. A place in it is a path of field names and
// indexes (['steps', 2, 'then', 0]); validateWorkflow names the same
// place as a JSON pointer into the request (/definition/steps/2/then/0).

export type Definition = components['schemas']['WorkflowDefinition'];
export type WorkflowNode = components['schemas']['WorkflowNode'];
export type Path = readonly (string | number)[];

/** A path as validateWorkflow's problems name it. */
export const pointer = (path: Path) => ['/definition', ...path].join('/');

export const samePath = (a: Path, b: Path) => a.join('/') === b.join('/');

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
 * branch without steps is absent. A parallel step's branch keeps its
 * list, empty, so steps can be added to it again. */
export function removeStep(def: Definition, list: Path, index: number): Definition {
  const steps = listAt(def, list).filter((_, i) => i !== index);
  const optional = list.length > 1 && list[list.length - 3] !== 'branches';
  return setAt(def, list, steps.length === 0 && optional ? undefined : steps);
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

/** A new step of `kind`: a parallel step starts with two branches. */
function newStep(def: Definition, kind: string): WorkflowNode {
  const step: WorkflowNode = { id: newId(def, kind), kind };
  if (kind === 'parallel') step.branches = [{ steps: [] }, { steps: [] }];
  return step;
}

/** Puts a new step of `kind` at `index` of the list at `list`. */
export function insertStep(def: Definition, list: Path, index: number, kind: string): Definition {
  const steps = [...listAt(def, list)];
  steps.splice(index, 0, newStep(def, kind));
  return setAt(def, list, steps);
}

/** A value the trigger or an earlier step gives: `ref` goes between
 * double braces, `step` is the step's id (absent for the trigger). */
export interface Reference extends Result {
  ref: string;
  step?: string;
  /** What a person called it: a form's question. */
  label?: string;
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
  out.push(...answers(def.trigger));
  let parent: unknown = def;
  for (let i = 0; i + 1 < path.length; i += 2) {
    const list = at(parent, [path[i] ?? '']);
    const index = Number(path[i + 1]);
    if (!Array.isArray(list)) break;
    for (const step of (list as WorkflowNode[]).slice(0, index)) out.push(...given(step, kinds));
    parent = list[index];
  }
  return out;
}

/** What a form trigger's questions give, each a text by its name. */
function answers(trigger: WorkflowNode): Reference[] {
  const { questions } = trigger;
  if (questions === null || typeof questions !== 'object') return [];
  return Object.entries(questions).map(([name, label]) => ({
    name,
    type: 'text',
    ref: `trigger.values.${name}`,
    ...(typeof label === 'string' && label !== '' ? { label } : {}),
  }));
}

/** The values a step gives the steps after it: its own results, and a
 * parallel step every branch's, as the steps after its join read them. */
function given(step: WorkflowNode, kinds: readonly WorkflowKind[]): Reference[] {
  if (typeof step.id !== 'string') return [];
  const id = step.id;
  const own = resultsOf(kindOf(kinds, step.kind, 'step')).map((r) => ({
    ...r,
    ref: `steps.${id}.${r.name}`,
    step: id,
  }));
  const branches = Array.isArray(step.branches) ? (step.branches as { steps?: unknown }[]) : [];
  const inner = branches.flatMap((b) =>
    Array.isArray(b.steps) ? (b.steps as WorkflowNode[]).flatMap((s) => given(s, kinds)) : [],
  );
  return [...own, ...inner];
}

/** A list of steps the definition holds: the workflow's own, a step's
 * (its `field`: then, otherwise, recover) or a branch of a parallel
 * step's (`branch`, from 0). `owner` is the step that holds it. */
export interface StepList {
  list: Path;
  owner?: Path;
  field?: string;
  branch?: number;
}

/** Every list of steps in reading order, at any depth, as the catalog
 * gives a step its lists: a condition both its branches, a step the
 * steps that recover once it says recover or has them, a parallel step
 * each of its branches. */
export function stepLists(def: Definition, kinds: readonly WorkflowKind[]): StepList[] {
  const out: StepList[] = [];
  const walk = (list: Path) => {
    listAt(def, list).forEach((step, i) => {
      const owner = [...list, i];
      for (const l of stepListsOf(step, owner, kinds)) {
        out.push({ ...l, owner });
        walk(l.list);
      }
    });
  };
  out.push({ list: ['steps'] });
  walk(['steps']);
  return out;
}

/** Every step's path, at any depth, list by list. */
export const stepsOf = (def: Definition, kinds: readonly WorkflowKind[]): Path[] =>
  stepLists(def, kinds).flatMap(({ list }) => listAt(def, list).map((_, i) => [...list, i]));

/** Whether a step calls another system, which a person confirms: through a
 * connector, or at a URL (a call's, or where a message's answers go). */
export const makesCalls = (def: Definition, kinds: readonly WorkflowKind[]): boolean =>
  stepsOf(def, kinds).some((path) => {
    const step = at(def, path) as WorkflowNode;
    const kind = kindOf(kinds, step.kind, 'step');
    return (
      step.kind === 'connector' ||
      (kind !== undefined &&
        fieldsOf(kind).some((f) => f.control === 'url' && step[f.name] !== undefined))
    );
  });

/** The lists of steps the step at `path` holds: one for each such field,
 * and one for each branch of a parallel step. */
export function stepListsOf(
  step: WorkflowNode,
  path: Path,
  kinds: readonly WorkflowKind[],
): { list: Path; field: string; branch?: number }[] {
  return listsOf(step, kinds).flatMap((f) => {
    if (f.control !== 'branches') return [{ list: [...path, f.name], field: f.name }];
    const branches = (step.branches as unknown[] | undefined) ?? [];
    return branches.map((_, b) => ({
      list: [...path, f.name, b, 'steps'],
      field: f.name,
      branch: b,
    }));
  });
}

/** The fields of a step that hold steps, as its list shows them. */
export function listsOf(step: WorkflowNode, kinds: readonly WorkflowKind[]): Field[] {
  const recovers = step.onFailure === 'recover' || step.recover !== undefined;
  const kind = kindOf(kinds, step.kind, 'step');
  if (!kind) return [];
  return fieldsOf(kind)
    .filter(holdsSteps)
    .filter((f) => f.name !== 'recover' || recovers);
}

const startsWith = (path: Path, prefix: Path) =>
  prefix.length <= path.length && prefix.every((p, i) => path[i] === p);

/** The lists the step at `path` may move to: every other, but those it
 * holds itself. */
export function targetsOf(def: Definition, kinds: readonly WorkflowKind[], path: Path): StepList[] {
  const from = path.slice(0, -1);
  return stepLists(def, kinds).filter(
    (l) => !startsWith(l.list, path) && l.list.join('/') !== from.join('/'),
  );
}

/** Moves the step at `path` into the list at `to`, before the step at
 * `index` as the list is before the move (its end when absent); a path
 * after the step in the same list names one index lower once it left.
 * With the step's new path. */
export function moveStepTo(
  def: Definition,
  path: Path,
  to: Path,
  index?: number,
): [Definition, Path] {
  const step = at(def, path) as WorkflowNode | undefined;
  const from = path.slice(0, -1);
  const fromIndex = Number(path[path.length - 1]);
  if (!step || startsWith(to, path)) return [def, path];
  const left = removeStep(def, from, fromIndex);
  const shifted =
    startsWith(to, from) && to.length > from.length && Number(to[from.length]) > fromIndex
      ? to.map((p, i) => (i === from.length ? Number(p) - 1 : p))
      : to;
  const steps = [...listAt(left, shifted)];
  const same = shifted.join('/') === from.join('/');
  const asked = index ?? Infinity;
  const place = Math.min(steps.length, same && asked > fromIndex ? asked - 1 : asked);
  steps.splice(place, 0, step);
  return [setAt(left, shifted, steps), [...shifted, place]];
}
