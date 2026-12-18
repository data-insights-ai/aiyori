// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';

type Definition = components['schemas']['AssistantTemplateDefinition'];
type Problem = components['schemas']['AssistantTemplateProblem'];

// The shipped templates as the server serves them: the daily standup,
// shortened. The mock checks a definition's top-level fields only; the
// server checks its parameters, references and parts.

const standup: Definition = {
  id: 'daily-standup',
  version: 1,
  texts: {
    en: {
      title: 'Daily standup',
      summary: 'Posts the standup questions in a channel, then sums up the answers.',
      parameters: { channel: 'Channel of the standup', questions: 'Questions' },
    },
    de: {
      title: 'Tägliches Standup',
      summary: 'Stellt die Standup-Fragen in einem Kanal und fasst die Antworten zusammen.',
      parameters: { channel: 'Kanal des Standups', questions: 'Fragen' },
    },
    es: {
      title: 'Reunión diaria',
      summary: 'Publica las preguntas de la reunión en un canal y resume las respuestas.',
      parameters: { channel: 'Canal de la reunión', questions: 'Preguntas' },
    },
  },
  parameters: [
    { name: 'channel', type: 'channel', example: 'Team channel' },
    { name: 'questions', type: 'text', maxLength: 2000, example: 'What blocks you?' },
  ],
  parts: [
    { kind: 'assistant', displayName: 'Standup', instructions: 'Sum up the answers.' },
    { kind: 'membership', channelId: '{{params.channel}}' },
    {
      kind: 'workflow',
      scope: 'channel',
      channelId: '{{params.channel}}',
      name: 'Daily standup',
      definition: {
        trigger: { kind: 'command', command: 'standup' },
        steps: [
          { kind: 'post', id: 'questions', text: '{{params.questions}}' },
          {
            kind: 'assistant',
            id: 'summary',
            assistantId: { example: 'Standup' },
            instruction: 'Sum up the answers in this thread.',
          },
        ],
      },
    },
  ],
};

export const shipped = [standup];
const fields = ['id', 'version', 'texts', 'parameters', 'parts'];

function problems(definition: Record<string, unknown>): Problem[] {
  return Object.keys(definition)
    .filter((name) => !fields.includes(name))
    .map((name) => ({
      path: `/definition/${name}`,
      code: 'unknownField',
      params: { of: 'a definition' },
      message: 'is no field of a definition',
    }));
}

export const templateHandlers = [
  http.get('/assistant-templates', ({ response }) =>
    response(200).json({
      items: shipped.map((d) => ({
        id: d.id,
        version: d.version,
        source: 'shipped',
        texts: d.texts,
      })),
    }),
  ),
  http.get('/assistant-templates/{templateId}', ({ params, response }) => {
    const d = shipped.find((t) => t.id === params.templateId);
    return d
      ? response(200).json({ id: d.id, version: d.version, source: 'shipped', definition: d })
      : response('default').json(problem(404), { status: 404 });
  }),
  http.post('/assistant-template-validations', async ({ request, response }) => {
    const found = problems((await request.json()).definition);
    return response(200).json({ valid: found.length === 0, problems: found });
  }),
];
