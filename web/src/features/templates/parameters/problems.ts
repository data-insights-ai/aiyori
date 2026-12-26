// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What is wrong with a form's values, found before they are sent, in the
// server's codes. The server checks them all again, and alone what a
// browser cannot tell: whether a channel, a person or a time zone exists.
import type { AssistantChoice, Parameter, Problem } from '../queries';
import type { Values } from './values';

// An address as the guest invitation takes it.
const address = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
export const isAddress = (v: string) => address.test(v);

const timeOfDay = /^([01][0-9]|2[0-3]):[0-5][0-9]$/;
const maxTargets = 10;
const maxWords = 20;
export const maxWordLength = 50;

type Found = Pick<Problem, 'code' | 'params'>;

const empty = (v: unknown) =>
  v === undefined || (typeof v === 'string' && v.trim() === '') || (Array.isArray(v) && !v.length);

// Characters as the server counts them, so an emoji is one.
const plain = (v: string, max: number): Found | undefined =>
  Array.from(v).length > max || v.includes('{{')
    ? { code: 'plainText', params: { max } }
    : undefined;

const atMost = (v: unknown[], max: number): Found | undefined =>
  v.length > max ? { code: 'list', params: { min: 1, max } } : undefined;

function wrong(p: Parameter, v: unknown): Found | undefined {
  if (empty(v)) return { code: 'needed' };
  if (Array.isArray(v)) return wrongList(p, v.map(String));
  const text = String(v);
  if (p.type === 'text') return plain(text, p.maxLength ?? Infinity);
  if (p.type === 'timeOfDay' && !timeOfDay.test(text)) return { code: 'timeOfDay' };
  if (p.type === 'choice' && !p.values?.includes(text))
    return { code: 'oneOf', params: { values: (p.values ?? []).join(', ') } };
  return undefined;
}

function wrongList(p: Parameter, v: string[]): Found | undefined {
  if (p.type === 'words')
    return (
      atMost(v, maxWords) ??
      v.map((word) => plain(word, maxWordLength)).find((found) => found !== undefined)
    );
  if (p.type === 'addresses' && !v.every(isAddress)) return { code: 'address' };
  return p.type === 'weekdays' ? undefined : atMost(v, maxTargets);
}

const problemAt = (path: string, found: Found): Problem => ({
  path,
  message: found.code,
  ...found,
});

/** What is wrong with the parameters' values, at most one for each. */
export function valueProblems(parameters: readonly Parameter[], values: Values): Problem[] {
  return parameters.flatMap((p) => {
    const found = wrong(p, values[p.name]);
    return found ? [problemAt(`/values/${p.name}`, found)] : [];
  });
}

/** What the choice of the agent lacks. */
export function agentProblems(agent: AssistantChoice): Problem[] {
  const chosen =
    agent.agentId !== undefined ? agent.agentId : agent.owner && agent.provider && agent.model;
  return chosen ? [] : [problemAt('/agent', { code: 'needed' })];
}
