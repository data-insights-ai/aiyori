// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { incident } from './incident';

type Definition = components['schemas']['AgentTemplateDefinition'];
type Problem = components['schemas']['AgentTemplateProblem'];

// The templates as the server serves them, shortened: the daily standup,
// one with a new channel and guests, which the release ships none of yet,
// the dashboard with a data set and a document, the weekly digest with a
// workflow per channel, and the incident companion (incident.ts). The mock checks a definition's top-level fields
// only; the server checks its parameters, references and parts.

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
    { kind: 'agent', displayName: 'Standup', instructions: 'Sum up the answers.' },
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
            kind: 'agent',
            id: 'summary',
            agentId: { example: 'Standup' },
            instruction: 'Sum up the answers in this thread.',
          },
        ],
      },
    },
  ],
};

const projectLabels = { project: 'Project', team: 'Team', guests: 'Guests' };
const project: Definition = {
  id: 'project-channel',
  version: 1,
  texts: {
    en: {
      title: 'Project channel',
      summary: 'Opens a private channel for a project with its team and guests.',
      parameters: projectLabels,
    },
    de: {
      title: 'Projektkanal',
      summary: 'Eröffnet einen privaten Kanal für ein Projekt mit Team und Gästen.',
      parameters: { project: 'Projekt', team: 'Team', guests: 'Gäste' },
    },
    es: {
      title: 'Canal de proyecto',
      summary: 'Abre un canal privado para un proyecto con su equipo y sus invitados.',
      parameters: { project: 'Proyecto', team: 'Equipo', guests: 'Invitados' },
    },
  },
  parameters: [
    { name: 'project', type: 'text', maxLength: 60, example: 'acme' },
    { name: 'team', type: 'people', example: ['Bob'] },
    { name: 'guests', type: 'addresses', example: ['guest@example.com'] },
  ],
  parts: [
    {
      kind: 'channel',
      as: 'room',
      channelKind: 'private',
      name: '{{params.project}}',
      topic: 'The project {{params.project}}',
      labels: ['customer'],
      members: '{{params.team}}',
      guests: '{{params.guests}}',
    },
    { kind: 'agent', displayName: 'Project helper', instructions: 'Answer questions.' },
    { kind: 'membership', channelId: '{{params.room}}' },
  ],
};

const figures = '{{params.figures}}';
const dashboard: Definition = {
  id: 'dashboard',
  version: 1,
  texts: {
    en: {
      title: 'Dashboard',
      summary: 'Creates a document in a channel that shows a figure over time.',
      parameters: { channel: 'Channel of the dashboard', figure: 'Name of the figure' },
    },
    de: {
      title: 'Dashboard',
      summary: 'Legt in einem Kanal ein Dokument an, das eine Kennzahl im Zeitverlauf zeigt.',
      parameters: { channel: 'Kanal des Dashboards', figure: 'Name der Kennzahl' },
    },
    es: {
      title: 'Panel',
      summary: 'Crea en un canal un documento que muestra una cifra a lo largo del tiempo.',
      parameters: { channel: 'Canal del panel', figure: 'Nombre de la cifra' },
    },
  },
  parameters: [
    { name: 'channel', type: 'channel', example: 'Team channel' },
    { name: 'figure', type: 'text', maxLength: 64, example: 'Orders per day' },
  ],
  parts: [
    { kind: 'agent', displayName: 'Dashboard', instructions: 'Answer questions on the figures.' },
    {
      kind: 'dataset',
      as: 'figures',
      channelId: '{{params.channel}}',
      name: '{{params.figure}}',
      keyColumn: 'time',
      columns: [
        { name: 'time', type: 'time' },
        { name: 'value', type: 'number' },
      ],
    },
    {
      kind: 'workflow',
      scope: 'channel',
      channelId: '{{params.channel}}',
      name: 'Dashboard: {{params.figure}}',
      definition: {
        trigger: { kind: 'webhook' },
        steps: [
          {
            id: 'figure',
            kind: 'dataset',
            dataSet: figures,
            cells: { time: '{{trigger.body.time}}', value: '{{trigger.body.value}}' },
          },
        ],
      },
    },
    {
      kind: 'document',
      channelId: '{{params.channel}}',
      title: '{{params.figure}}',
      markdown: `[listDataSetRows](<aiyori:live/data?as=table&dataSetId=${figures}>)`,
    },
  ],
};

const digest: Definition = {
  id: 'weekly-digest',
  version: 1,
  texts: {
    en: {
      title: 'Weekly digest',
      summary:
        'Once a week your agent reads the channels you choose and sums them up for you alone.',
      parameters: { channels: 'Channels to read', days: 'Day of the digest', time: 'Time' },
    },
    de: {
      title: 'Wochenübersicht',
      summary:
        'Einmal pro Woche liest Ihr Agent die gewählten Kanäle und fasst sie nur für Sie zusammen.',
      parameters: {
        channels: 'Kanäle, die gelesen werden',
        days: 'Tag der Übersicht',
        time: 'Uhrzeit der Übersicht',
      },
    },
    es: {
      title: 'Resumen semanal',
      summary:
        'Una vez por semana su agente lee los canales que usted elija y los resume solo para usted.',
      parameters: { channels: 'Canales que se leen', days: 'Día del resumen', time: 'Hora' },
    },
  },
  parameters: [
    { name: 'channels', type: 'channels', example: ['Team channel'] },
    { name: 'days', type: 'weekdays', example: ['fri'] },
    { name: 'time', type: 'timeOfDay', example: '15:00' },
  ],
  parts: [
    {
      kind: 'agent',
      as: 'direct',
      displayName: 'Weekly digest',
      instructions: 'You sum up a channel for one person.',
    },
    {
      kind: 'workflow',
      scope: 'person',
      channelId: '{{params.channels}}',
      name: 'Weekly digest: {{params.channels}}',
      definition: {
        trigger: {
          kind: 'schedule',
          times: ['{{params.time}}'],
          weekdays: '{{params.days}}',
          timeZone: 'Europe/Vienna',
        },
        steps: [
          {
            id: 'digest',
            kind: 'agent',
            agentId: { example: 'Weekly digest' },
            place: '{{params.direct}}',
            reads: '{{params.channels}}',
            thread: 'none',
            instruction:
              '{{params.channels}}: sum up the last seven days of this channel, whose messages you are given: first the decisions, then the action items, then the risks.',
          },
        ],
      },
    },
  ],
};

export const shipped = [standup, project, dashboard, digest, incident];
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
  http.get('/agent-templates', ({ response }) =>
    response(200).json({
      items: shipped.map((d) => ({
        id: d.id,
        version: d.version,
        source: 'shipped',
        texts: d.texts,
      })),
    }),
  ),
  http.get('/agent-templates/{templateId}', ({ params, response }) => {
    const d = shipped.find((t) => t.id === params.templateId);
    return d
      ? response(200).json({ id: d.id, version: d.version, source: 'shipped', definition: d })
      : response('default').json(problem(404), { status: 404 });
  }),
  http.post('/agent-template-validations', async ({ request, response }) => {
    const found = problems((await request.json()).definition);
    return response(200).json({ valid: found.length === 0, problems: found });
  }),
];
