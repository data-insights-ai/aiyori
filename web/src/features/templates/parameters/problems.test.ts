// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Parameter } from '../queries';
import { agentProblems, valueProblems } from './problems';

const at = (type: Parameter['type'], more: Partial<Parameter> = {}): Parameter => ({
  name: 'it',
  type,
  example: '',
  ...more,
});
const many = (n: number, one: string) => Array.from({ length: n }, () => one);
const id = '0197a1b2-0000-7000-8000-000000000001';

// The server's rule (checker.value in internal/modules/templates/internal/definition).
test.each<[string, Parameter, unknown, string[]]>([
  ['a channel', at('channel'), id, []],
  ['no channel', at('channel'), '', ['needed']],
  ['no channels', at('channels'), [], ['needed']],
  ['too many people', at('people'), many(11, id), ['list']],
  ['an address', at('addresses'), ['eve@client.example'], []],
  ['no address', at('addresses'), ['eve@client.example', 'eve'], ['address']],
  ['a text', at('text', { maxLength: 3 }), 'abc', []],
  ['an emoji is one character', at('text', { maxLength: 1 }), '🎉', []],
  ['a blank text', at('text', { maxLength: 3 }), '  ', ['needed']],
  ['a long text', at('text', { maxLength: 3 }), 'abcd', ['plainText']],
  ['a reference in a text', at('text', { maxLength: 30 }), 'a {{trigger.text}}', ['plainText']],
  ['a reference in a word', at('words'), ['a', '{{b'], ['plainText']],
  ['too many words', at('words'), many(21, 'a'), ['list']],
  ['a time', at('timeOfDay'), '09:30', []],
  ['no time of a day', at('timeOfDay'), '24:00', ['timeOfDay']],
  ['no weekday', at('weekdays'), [], ['needed']],
  ['no zone', at('timeZone'), '', ['needed']],
  ['a choice', at('choice', { values: ['a', 'b'] }), 'b', []],
  ['another choice', at('choice', { values: ['a', 'b'] }), 'c', ['oneOf']],
])('%s', (_, parameter, value, codes) => {
  const found = valueProblems([parameter], { it: value });
  expect(found.map((p) => p.code)).toEqual(codes);
  expect(found.every((p) => p.path === '/values/it')).toBe(true);
});

test.each([
  ['an existing agent', { agentId: id }, 0],
  ['none chosen', { agentId: '' }, 1],
  ['a new one', { owner: 'me' as const, provider: 'anthropic', model: 'm' }, 0],
  ['a new one without a model', { owner: 'me' as const, provider: '', model: '' }, 1],
])('the agent: %s', (_, agent, problems) => {
  expect(agentProblems(agent)).toHaveLength(problems);
});
