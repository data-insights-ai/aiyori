// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { addMessage, me } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { hasGoogleClient } from '../../connectors/mocks/installationApps';
import { hasGoogle } from '../../google/mocks/accounts';
import { nextId } from './meetings';

type MeetingCall = components['schemas']['MeetingCall'];
type Tool = components['schemas']['MeetingToolName'];

// Video calls as the server makes them: a person connects a Google
// account (the connectors mock), and /meet then posts a card with the
// call's link as their message. No meeting tool is called.

const isCallTool = (tool: Tool) => tool === 'google' && hasGoogleClient();

/** Starts a call at tool and posts its card in the channel. */
function startCall(
  tool: Tool,
  channelId: string,
  body: { title?: string; threadRootId?: string },
): MeetingCall {
  const code = `abc-mock-${nextId().slice(-3)}`;
  const joinUrl = `https://meet.google.com/${code}`;
  const message = addMessage(channelId, me(), '', {
    ...(body.threadRootId === undefined ? {} : { threadRootId: body.threadRootId }),
  });
  message.cards = [
    {
      title: body.title ?? 'Google Meet',
      titleLink: joinUrl,
      text: `<${joinUrl}>`,
      footer: `Google Meet · ${code}`,
    },
  ];
  mockRealtime.emit(`channel:${channelId}`, {
    type: 'message.posted',
    channelId,
    messageId: message.id,
  });
  return {
    tool,
    joinUrl,
    code,
    ...(body.title === undefined ? {} : { title: body.title }),
    channelId,
    messageId: message.id,
    startedAt: new Date().toISOString(),
  };
}

/** The tool a call goes to: the one asked for, else the connected one,
 * else the one set up. */
function toolFor(asked: Tool | undefined): Tool | undefined {
  if (asked !== undefined) return isCallTool(asked) ? asked : undefined;
  return isCallTool('google') ? 'google' : undefined;
}

export const callHandlers = [
  http.post('/channels/{channelId}/meeting-calls', async ({ params, request, response }) => {
    const body = await request.json();
    const tool = toolFor(body.tool);
    if (tool === undefined) return response('default').json(problem(422), { status: 422 });
    if (!hasGoogle()) return response('default').json(problem(409), { status: 409 });
    return response(201).json(startCall(tool, params.channelId, body));
  }),
];

/** Whether /meet is in the composer's menu: a call tool is set up. */
export const mockMeetOn = () => isCallTool('google');
