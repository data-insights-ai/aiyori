// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';

const agentId = { example: 'Incident companion' };

/** The incident companion as the server serves it, shortened: a workflow
 * whose steps hold others and take a run's values. */
export const incident: components['schemas']['AgentTemplateDefinition'] = {
  id: 'incident-companion',
  version: 1,
  texts: {
    en: {
      title: 'Incident companion',
      summary: 'Asks for the state of an incident until it is over, then drafts the postmortem.',
      parameters: { channel: 'Channel for incidents', button: 'Button that ends the incident' },
    },
    de: {
      title: 'Vorfallbegleitung',
      summary:
        'Fragt bis zum Ende eines Vorfalls nach dem Stand und entwirft dann den Abschlussbericht.',
      parameters: {
        channel: 'Kanal für Vorfälle',
        button: 'Schaltfläche, die den Vorfall beendet',
      },
    },
    es: {
      title: 'Acompañante de incidentes',
      summary:
        'Pregunta por el estado de un incidente hasta que termina y redacta el informe posterior.',
      parameters: { channel: 'Canal para los incidentes', button: 'Botón que cierra el incidente' },
    },
  },
  parameters: [
    { name: 'channel', type: 'channel', example: 'Operations channel' },
    { name: 'button', type: 'text', maxLength: 40, example: 'Resolved' },
  ],
  parts: [
    {
      kind: 'agent',
      displayName: 'Incident companion',
      instructions: 'You help a team through incidents, briefly and without blame.',
    },
    { kind: 'membership', channelId: '{{params.channel}}' },
    {
      kind: 'workflow',
      scope: 'channel',
      channelId: '{{params.channel}}',
      name: 'Incident companion',
      definition: {
        trigger: { kind: 'command', command: 'incident', label: 'Open an incident' },
        steps: [
          {
            id: 'opened',
            kind: 'post',
            text: '{{trigger.person}}: {{trigger.text}}',
            buttons: ['{{params.button}}'],
          },
          {
            id: 'updates',
            kind: 'repeat',
            everyMinutes: 30,
            forMinutes: 480,
            untilPressed: '{{steps.opened.message}}',
            do: [{ id: 'question', kind: 'post', text: 'What is the current state?' }],
          },
          {
            id: 'draft',
            kind: 'agent',
            agentId,
            instruction: 'Draft the postmortem of the incident in this thread.',
          },
          {
            id: 'postmortem',
            kind: 'document',
            write: 'create',
            title: 'Postmortem: {{trigger.text}}',
            text: '{{steps.draft.text}}',
            onFailure: 'recover',
            recover: [
              {
                id: 'untitled',
                kind: 'document',
                write: 'create',
                title: 'Postmortem',
                text: '{{steps.draft.text}}',
              },
            ],
          },
        ],
      },
    },
  ],
};
