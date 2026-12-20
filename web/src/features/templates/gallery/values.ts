// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { AssistantChoice, Parameter, Problem } from '../queries';

export type Values = Record<string, unknown>;

/** Whose assistant the template uses: a new one of the caller's or, for
 * an admin, of the organization, or one that exists. */
export type AssistantMode = 'me' | 'organization' | 'existing';

export interface AssistantDraft {
  mode: AssistantMode;
  provider: string;
  model: string;
  assistantId: string;
}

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

/** The assistant choice as the API takes it. */
export function assistantChoice(d: AssistantDraft): AssistantChoice {
  if (d.mode === 'existing') return { assistantId: d.assistantId };
  return { owner: d.mode, provider: d.provider, model: d.model };
}

/** A problem in the reader's language, by its code and params: the
 * template's own codes, then a workflow's, else the server's English
 * message for a code a later release added. */
export function useProblemText() {
  const { t, i18n } = useTranslation();
  return (p: Problem) => {
    const code = p.code;
    const key = [`templates.problem.${code}`, `workflows.problem.${code}`].find((k) =>
      i18n.exists(k),
    );
    return key ? t(key, { ...(p.params ?? {}), open: '{{', close: '}}' }) : p.message;
  };
}

/** The problems by the field they belong to: a parameter's name, or
 * "assistant" for the assistant's choice. */
export function problemsByField(problems: readonly Problem[], text: (p: Problem) => string) {
  const out = new Map<string, string[]>();
  for (const p of problems) {
    const field = /^\/(?:values\/([^/]+)|(assistant))/.exec(p.path);
    const name = field?.[1] ?? field?.[2] ?? '';
    out.set(name, [...(out.get(name) ?? []), text(p)]);
  }
  return out;
}
