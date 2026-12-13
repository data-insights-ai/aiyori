// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { answerPace } from './answers';
import { me } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

type StreamedAnswer = components['schemas']['CommandAnswer'];

// The private answers of the caller's assistant, to their slash commands
// and translations (operations tagged assistant), as the server keeps
// them: each streams word by word, told on user:<id> by id with
// "command.answer.updated", until it is done; dismissing deletes it.
const answers = new Map<string, StreamedAnswer>();
// The next word of each answer still streaming.
const running = new Set<ReturnType<typeof setTimeout>>();

/** Stops the answers still streaming and forgets them: an answer a test
 * left streaming does not go on into the next test's fresh mocks. */
export function resetCommandAnswerMock() {
  for (const next of running) clearTimeout(next);
  running.clear();
  answers.clear();
}

/** Starts streaming markdown as assistantId's answer and returns its id;
 * a translation's answer is marked with what it translates. */
export function streamCommandAnswer(
  assistantId: string,
  markdown: string,
  translation?: StreamedAnswer['translation'],
): string {
  const answer: StreamedAnswer = {
    id: crypto.randomUUID(),
    assistantId,
    state: 'writing',
    markdown: '',
    ...(translation === undefined ? {} : { translation }),
  };
  answers.set(answer.id, answer);
  const words = markdown.split(/(?<= )/);
  const step = (i: number) => {
    const next = setTimeout(() => {
      running.delete(next);
      if (!answers.has(answer.id)) return;
      answer.markdown = words.slice(0, i + 1).join('');
      if (i === words.length - 1) answer.state = 'done';
      mockRealtime.emit(`user:${me()}`, { type: 'command.answer.updated', answerId: answer.id });
      if (i < words.length - 1) step(i + 1);
    }, answerPace());
    running.add(next);
  };
  step(0);
  return answer.id;
}

export const commandAnswerHandlers = [
  http.get('/command-answers/{answerId}', ({ params, response }) => {
    const answer = answers.get(params.answerId);
    return answer
      ? response(200).json({ ...answer })
      : response('default').json(problem(404), { status: 404 });
  }),
  http.delete('/command-answers/{answerId}', ({ params, response }) => {
    answers.delete(params.answerId);
    return response(204).empty();
  }),
];

/** The answers kept now, for tests that check one was deleted. */
export function keptCommandAnswers(): string[] {
  return [...answers.keys()];
}
