// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { mockKinds } from '../mocks/validation';
import { readWorkflowFile, writeWorkflowFile } from './workflowFile';

const definition = {
  trigger: { kind: 'command', command: 'ask' },
  steps: [{ id: 'a', kind: 'post', text: 'Hi', recover: [{ id: 'b', kind: 'wait' }] }],
};

test('a workflow comes back from its file as it was, without what is not its own', async () => {
  const file = writeWorkflowFile({ name: 'Über: Fragen?', definition, ...{ ownerId: 'x' } });
  expect(file.name).toBe('Über-Fragen.json');
  const text = await file.content.text();
  expect(text).not.toContain('ownerId');
  expect(readWorkflowFile(text, mockKinds)).toEqual({ name: 'Über: Fragen?', definition });
});

const withSteps = (...steps: unknown[]) =>
  JSON.stringify({ name: 'x', definition: { ...definition, steps } });

const deep = (levels: number) =>
  `{"name":"x","definition":{"trigger":{"kind":"command"},"steps":[{"id":"a","kind":"post","x":${'['.repeat(levels)}${']'.repeat(levels)}}]}}`;

test('a step of a kind that is not here is kept', () => {
  expect(readWorkflowFile(withSteps({ id: 'a', kind: 'later', x: 1 }), mockKinds)).toBeDefined();
});

test.each([
  ['no JSON', 'name: x'],
  ['another file', '{"id":"x"}'],
  ['no steps', '{"name":"x","definition":{"trigger":{"kind":"command"}}}'],
  ['a step without a kind', withSteps({})],
  ['no step', withSteps(null)],
  ['nested steps that are no list', withSteps({ id: 'a', kind: 'condition', then: 'b' })],
  ['a repeat over no list', withSteps({ id: 'a', kind: 'repeat', do: {} })],
  ['a repeat over no step', withSteps({ id: 'a', kind: 'repeat', do: [null] })],
  ['a branch without steps', withSteps({ id: 'a', kind: 'parallel', branches: [{}] })],
  ['no comparison', withSteps({ id: 'a', kind: 'condition', comparisons: [null] })],
  [
    'a comparison of no text',
    withSteps({ id: 'a', kind: 'condition', comparisons: [{ value: { a: 1 }, op: 'equals' }] }),
  ],
  ['a text that is none', withSteps({ id: 'a', kind: 'post', text: {} })],
  ['values too deep in each other', deep(50_000)],
])('%s is refused', (_, text) => {
  expect(readWorkflowFile(text, mockKinds)).toBeUndefined();
});
