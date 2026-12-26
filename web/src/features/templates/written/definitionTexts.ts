// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Definition } from './queries';

// The texts of a definition a person reads and edits: whatever its parts
// say, wherever it stands. What is no text (kinds, places, times) stays as
// it is and is changed in the file.

/** Where a value is in a definition. */
type Path = readonly (string | number)[];

/** One text of a part: where it is, which part and which of its fields. */
export interface PartText {
  path: Path;
  /** The index of its part. */
  part: number;
  field: TextField;
  value: string;
}

const textFields = [
  'displayName',
  'instructions',
  'name',
  'topic',
  'title',
  'instruction',
  'text',
  'markdown',
  'content',
  'question',
] as const;
export type TextField = (typeof textFields)[number];

const isTextField = (key: string): key is TextField =>
  (textFields as readonly string[]).includes(key);

/** The fields that hold more than a line. */
export const isLong = (field: TextField) =>
  ['instructions', 'instruction', 'text', 'markdown', 'content', 'topic'].includes(field);

/** The texts of a definition's parts, in their order. A text that is one
 * reference alone is a value the person sets when applying. */
export function textsOf(definition: Definition): PartText[] {
  const found: PartText[] = [];
  const walk = (value: unknown, path: Path, part: number) => {
    if (Array.isArray(value)) {
      value.forEach((v, i) => {
        walk(v, [...path, i], part);
      });
      return;
    }
    if (typeof value !== 'object' || value === null) return;
    for (const [key, v] of Object.entries(value)) {
      if (typeof v !== 'string') walk(v, [...path, key], part);
      // The name of a data set's column is what its rows are read by.
      else if (isTextField(key) && !path.includes('columns') && !/^\{\{[^}]*\}\}$/.test(v))
        found.push({ path: [...path, key], part, field: key, value: v });
    }
  };
  definition.parts.forEach((p, i) => {
    walk(p, ['parts', i], i);
  });
  return found;
}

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
