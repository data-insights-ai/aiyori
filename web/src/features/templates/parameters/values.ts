// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Parameter, Problem } from '../queries';

export type Values = Record<string, unknown>;

// The example of a value a person sets once (a text, a time, a choice) is
// a sensible start; that of a channel or person is a neutral label, never
// one of this workspace, so those start empty (docs/explanation/templates.md, "Definition").
const startsWithExample = new Set(['text', 'words', 'timeOfDay', 'weekdays', 'choice']);
const lists = new Set(['channels', 'people', 'addresses', 'words', 'weekdays']);

/** The values the form starts with: the examples where they are real
 * values, the reader's time zone, and nothing for places and people. */
export function initialValues(parameters: readonly Parameter[], zone: string): Values {
  return Object.fromEntries(
    parameters.map((p) => {
      if (p.type === 'timeZone') return [p.name, zone];
      if (startsWithExample.has(p.type))
        return [p.name, p.example ?? (lists.has(p.type) ? [] : '')];
      return [p.name, lists.has(p.type) ? [] : ''];
    }),
  );
}

/** The problems by the field they belong to: a parameter's name, or
 * "agent" for the assistant's choice. */
export function problemsByField(problems: readonly Problem[], text: (p: Problem) => string) {
  const out = new Map<string, string[]>();
  for (const p of problems) {
    const field = /^\/(?:values\/([^/]+)|(agent))/.exec(p.path);
    const name = field?.[1] ?? field?.[2] ?? '';
    out.set(name, [...(out.get(name) ?? []), text(p)]);
  }
  return out;
}
