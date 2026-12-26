// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockProblems } from './validation';

type WorkflowNode = components['schemas']['WorkflowNode'];

// The cases of the server's rule (activity_test.go and everywhere_test.go
// in internal/modules/workflows/internal/definition).

const tell: WorkflowNode = { id: 'p', kind: 'tell', text: 'x' };
const post: WorkflowNode = { id: 'q', kind: 'post', text: 'x' };
const answer: WorkflowNode = { id: 'a', kind: 'post', answer: true, text: 'x' };
const call: WorkflowNode = {
  id: 'c',
  kind: 'call',
  url: 'https://example.com/',
  fields: { a: 'b' },
};
const recovering = (step: WorkflowNode): WorkflowNode => ({
  ...call,
  onFailure: 'recover',
  recover: [step],
});
const command: WorkflowNode = { kind: 'command', command: 'who' };
const everywhere: WorkflowNode = { ...command, everywhere: true };

test.each<[string, WorkflowNode, WorkflowNode[], string[]]>([
  ['tell after a command', command, [tell], []],
  ['tell on a schedule', { kind: 'schedule' }, [tell], ['/steps/0/kind starterTrigger']],
  ['tell before the answer', everywhere, [tell], ['/steps/0/kind afterAnswer']],
  ['tell after the answer', everywhere, [answer, tell], []],
  [
    "tell in a failed call's steps, before the answer",
    everywhere,
    [recovering(tell), answer],
    ['/steps/0/recover/0/kind afterAnswer'],
  ],
  ['an answer after calls', everywhere, [call, answer], []],
  ['an answer after a post', everywhere, [post, answer], ['/steps/1/answer answerFirst']],
  [
    "an answer in a failed call's steps",
    everywhere,
    [recovering(answer)],
    ['/steps/0/recover/0/answer answerFirst'],
  ],
  [
    'an answer to a command of one channel',
    command,
    [answer],
    ['/steps/0/answer everywhereCommand'],
  ],
  [
    'a visibility in one channel',
    { ...command, visibility: 'private' },
    [post],
    ['/trigger/visibility everywhereCommand'],
  ],
])('%s', (_, trigger, steps, want) => {
  const problems = mockProblems({ scope: 'channel', name: 'Who', definition: { trigger, steps } });
  expect(problems.map((p) => `${p.path.replace('/definition', '')} ${p.code}`)).toEqual(want);
});
