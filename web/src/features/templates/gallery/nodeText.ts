// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

/** A trigger or a step, as the rendered definition holds it. */
export type Node = Record<string, unknown> & { kind?: unknown; id?: unknown };

/** What the ids and examples in a step are called: the template's
 * assistant, a channel, and in the applier's own workflow the direct
 * conversation with the assistant. */
export interface Names {
  assistant: string;
  channel: (id: string) => string;
  own: boolean;
}

/** Steps with the steps nested in them (a condition's or a repeat step's,
 * a parallel step's branches) after them. */
export function flatten(steps: readonly Node[]): Node[] {
  return steps.flatMap((s) => [
    s,
    ...Object.values(s)
      .filter((v) => Array.isArray(v))
      .flatMap((nested: unknown[]) =>
        flatten(nested.flatMap((x) => (isBranch(x) ? x.steps : isNode(x) ? [x] : []))),
      ),
  ]);
}

const isBranch = (v: unknown): v is { steps: Node[] } =>
  typeof v === 'object' && v !== null && 'steps' in v && Array.isArray(v.steps);

const isNode = (v: unknown): v is Node =>
  typeof v === 'object' && v !== null && 'kind' in v && typeof v.kind === 'string';

/** The fields of a step that hold a channel. */
const places = ['place', 'channelId', 'reads'];

/** A field's value as words: an assistant by the template's, a channel by
 * name, a choice as the builder calls it, a list joined, a row's cells one
 * per line, and a value of the run by where it comes from, a step by its
 * number among steps. A nested step list shows as its own steps
 * (undefined). */
export function useNodeText(steps: readonly Node[], names: Names) {
  const { t, i18n } = useTranslation();
  const valueName = (name: string) => {
    const key = `workflows.value.${name}`;
    return i18n.exists(key) ? t(key) : name;
  };
  const referenced = (text: string) =>
    text.replace(
      /\{\{\s*(trigger|steps)\.([^{}]+?)\s*\}\}/g,
      (whole, from: string, path: string) => {
        if (from === 'trigger')
          return `[${t('workflows.editor.fromTrigger', { value: valueName(path) })}]`;
        const [id, ...rest] = path.split('.');
        const step = steps.findIndex((s) => s.id === id) + 1;
        if (step === 0) return whole;
        return `[${t('workflows.editor.fromStep', { step, value: valueName(rest.join('.')) })}]`;
      },
    );
  const words = (name: string, text: string) => {
    const key = `workflows.choice.${name}.${text}`;
    return /^\w+$/.test(text) && i18n.exists(key) ? t(key) : referenced(text);
  };
  const other = (v: unknown) => (typeof v === 'string' ? referenced(v) : JSON.stringify(v));

  return (name: string, value: unknown): string | undefined => {
    // The template's assistant fills every agent step (docs/explanation/templates.md).
    if (name === 'agentId') return names.assistant;
    if (typeof value === 'string') {
      return places.includes(name) ? names.channel(value) : words(name, value);
    }
    if (typeof value === 'number' || typeof value === 'boolean') return String(value);
    if (Array.isArray(value)) {
      if (value.some((v) => isNode(v) || isBranch(v))) return undefined;
      return value.map((v) => (typeof v === 'string' ? words(name, v) : other(v))).join(', ');
    }
    if (typeof value !== 'object' || value === null) return undefined;
    // What applying creates stands as an example with its name: a data set,
    // a channel, or the direct conversation it opens.
    if ('example' in value && typeof value.example === 'string') {
      if (!places.includes(name)) return value.example;
      return names.own
        ? t('templates.preview.directWith', { agent: names.assistant })
        : `#${value.example}`;
    }
    return Object.entries(value)
      .map(([k, v]) => `${k}: ${other(v)}`)
      .join('\n');
  };
}
