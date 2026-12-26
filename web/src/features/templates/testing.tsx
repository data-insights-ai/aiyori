// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { api } from '../../api/client';
import { useTopic } from '../../realtime/useTopic';
import { me, state } from '../chat/mocks/chatState';

/** Follows the signed-in person's events, as the app's shell does. */
export function MyTopic() {
  useTopic(`user:${me()}`);
  return null;
}

const general = state.channels.find((c) => c.name === 'general')?.id ?? '';

/** The standup applied in #general with a new assistant of Ada's. */
export async function applyStandup() {
  const { data } = await api.POST('/applied-agent-templates', {
    body: {
      templateId: 'daily-standup',
      templateVersion: 1,
      values: { channel: general, questions: 'What blocks you?' },
      agent: { owner: 'me', provider: 'anthropic', model: 'claude-sonnet-5-5' },
    },
  });
  if (!data) throw new Error('the standup was not applied');
  return data;
}

/** The project channel applied, which creates a channel. */
export async function applyProject() {
  const { error } = await api.POST('/applied-agent-templates', {
    body: {
      templateId: 'project-channel',
      templateVersion: 1,
      values: { project: 'acme', team: [], guests: [] },
      agent: { owner: 'me', provider: 'anthropic', model: 'claude-sonnet-5-5' },
    },
  });
  if (error) throw new Error('the project channel was not applied');
}
