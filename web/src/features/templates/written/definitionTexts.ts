// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Definition } from './queries';

// What a person reads before sharing a definition: every string its parts
// hold, wherever it stands, but those a list or the app sets. One this
// file does not know shows too, so nothing goes along unseen.

/** Where a value is in a definition. */
type Path = readonly (string | number)[];

/** The part something is in, or the values asked for when applying. */
export type PartOf = number | 'parameters';

/** One text of a part: where it is, which part and which of its fields. */
export interface PartText {
  path: Path;
  /** The index of its part, or the parameters'. */
  part: PartOf;
  field: string;
  /** Its place in a list of texts, such as a poll's options. */
  nth?: number;
  value: string;
  /** To read, not to edit: a number or a yes or no. */
  fixed?: true;
}

/** Fields whose value is chosen from a list, never written. */
const chosen = new Set([
  'kind',
  'type',
  'scope',
  'channelKind',
  'timeZone',
  'times',
  'weekdays',
  'mode',
  'join',
  'match',
  'op',
  'write',
  'votes',
  'section',
  'change',
  'visibility',
  'thread',
  'onFailure',
  'entryKind',
]);

/** The fields that hold keys a person names: a row's columns, a call's or
 * a connector's fields, a form's questions. */
const ownDicts = new Set(['cells', 'fields', 'input', 'questions']);

/** Whether a person named the key at path. One called "type" is no field of ours. */
const ownKeys = (path: Path) => path.slice(0, -1).some((key) => ownDicts.has(String(key)));

/** Fields other parts and rows name: changed here alone, they would no
 * longer hold together, so they are shown and changed in the file. */
const isName = (path: Path) => {
  const key = path.at(-1);
  if (ownKeys(path)) return false;
  if (path[0] === 'parameters' && key === 'name') return true;
  return (
    key === 'id' ||
    key === 'as' ||
    key === 'path' ||
    key === 'keyColumn' ||
    path.includes('columns')
  );
};

/** The fields that hold more than a line. */
export const isLong = (field: string) =>
  [
    'instructions',
    'instruction',
    'text',
    'markdown',
    'content',
    'topic',
    'body',
    'message',
  ].includes(field);

/** The strings of a definition's parts, in their order. One that is a
 * single reference is a value the person sets when applying. */
function stringsOf(definition: Definition): PartText[] {
  const found: PartText[] = [];
  const walk = (value: unknown, path: Path, field: string, part: PartOf) => {
    const own = ownKeys(path);
    if (chosen.has(field) && !own) return;
    if (typeof value === 'string') {
      const at = path.at(-1);
      // The key alone is the person's; its value is filled in later.
      if (value !== '' && /^\{\{[^}]*\}\}$/.test(value)) {
        if (own) found.push({ path, part, field, value: field, fixed: true });
        return;
      }
      found.push({ path, part, field, ...(typeof at === 'number' ? { nth: at + 1 } : {}), value });
    } else if (own && (typeof value === 'number' || typeof value === 'boolean')) {
      // Shown to read: a field for it would turn it into a text.
      found.push({ path, part, field, value: `${field}: ${String(value)}`, fixed: true });
    } else if (Array.isArray(value)) {
      value.forEach((v, i) => {
        walk(v, [...path, i], field, part);
      });
    } else if (typeof value === 'object' && value !== null) {
      for (const [key, v] of Object.entries(value)) walk(v, [...path, key], key, part);
    }
  };
  walk(definition.parameters ?? [], ['parameters'], '', 'parameters');
  definition.parts.forEach((p, i) => {
    walk(p, ['parts', i], '', i);
  });
  return found;
}

/** The texts one edits. */
export const textsOf = (definition: Definition) =>
  stringsOf(definition).filter((x) => !x.fixed && !isName(x.path));

/** The names of a part's steps, buttons, columns and files, each once. */
export const namesOf = (definition: Definition, part: PartOf) => [
  ...new Set(
    stringsOf(definition)
      .filter((x) => x.part === part && (x.fixed ?? isName(x.path)))
      .map((x) => x.value),
  ),
];

/** `definition` with `value` at `path`. */
export function withValue(definition: Definition, path: Path, value: unknown): Definition {
  const put = (at: unknown, [head, ...rest]: Path): unknown => {
    if (head === undefined) return value;
    if (Array.isArray(at)) return at.map((v: unknown, i) => (i === head ? put(v, rest) : v));
    const fields = at as Record<string, unknown>;
    return { ...fields, [head]: put(fields[head], rest) };
  };
  return put(definition, path) as Definition;
}
