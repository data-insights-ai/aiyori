// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import {
  mockAccounts,
  mockDeleteAccount,
  mockSignedInRecently,
} from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { problem, signInAgain } from '../../../mocks/problem';

type Policy = components['schemas']['RetentionPolicy'];
type Export = components['schemas']['PersonalDataExport'];

// The server's fixed periods: ten years for runs, the audit minimum.
const initial: Policy = {
  messageDays: 0,
  notificationReadDays: 90,
  notificationDays: 365,
  agentRunDays: 3653,
  auditDays: 365,
};

const state = { policy: initial, channels: new Map<string, number>() };

/** Starts the mock with the default policy, or with change applied; tests call it. */
export function resetComplianceMock(change: Partial<Policy> = {}) {
  state.policy = { ...initial, ...change };
  state.channels = new Map();
}

function channelRetention(channelId: string) {
  const own = state.channels.get(channelId) ?? 0;
  const ws = state.policy.messageDays;
  const effective = own === 0 ? ws : ws === 0 ? own : Math.min(own, ws);
  return { channelId, messageDays: own, effectiveDays: effective };
}

/** A run an event rule of #general started, as the export lists it. */
function ruleRun(at: string): Export['agentRuns'][number] {
  return {
    startedAt: at,
    agentId: '0193a5d0-0000-7000-8000-0000000000e1',
    trigger: 'eventRule',
    channelId: 'c1',
    model: 'claude-sonnet-5-5',
    inputTokens: 1200,
    outputTokens: 180,
    cacheReadTokens: 0,
    cacheWriteTokens: 0,
    costUsd: 0.002,
  };
}

/** The signed-in person's export: their account, one message and one run. */
const defaultPreferences: Export['preferences'] = {
  theme: 'auto',
  density: 'comfortable',
  language: 'auto',
  timeFormat: 'auto',
  sendKey: 'enter',
  linkPreviews: true,
  previewMyLinks: true,
  unreadSection: false,
  joinLeave: true,
};

const defaultNotificationSettings: Export['notificationSettings'] = {
  level: 'all',
  sound: true,
  keywords: [],
  timeZone: 'UTC',
  scheduleEnabled: false,
  reactions: 'activity',
  agentReactions: false,
};

function exportedAccount(at: string): Export['account'] {
  const me = mockAccounts()[0];
  return {
    id: me?.id ?? '',
    email: me?.email ?? '',
    displayName: me?.displayName ?? '',
    role: me?.role ?? 'member',
    createdAt: me?.createdAt ?? at,
    title: '',
    pronouns: '',
    timeZone: '',
    phone: '',
    emailVisible: false,
  };
}

const noDocuments = {
  documents: [],
  documentChanges: [],
  documentVersions: [],
  documentEdits: [],
  sealedDocumentEntries: [],
};
const exportedMessage = (at: string): Export['messages'][number] => ({
  id: '0193a5d0-0000-7000-a000-000000000001',
  channelId: 'c1',
  createdAt: at,
  deleted: false,
  encrypted: false,
  text: 'Hello',
});
const noTemplates = { appliedTemplates: [], agentTemplates: [] };
const noDataSets = { dataSets: [], dataSetRows: [] };

function exported(): Export {
  const at = new Date().toISOString();
  return {
    exportedAt: at,
    account: exportedAccount(at),
    preferences: defaultPreferences,
    sessions: [],
    passkeys: [],
    apiKeys: [],
    groups: [],
    signOnLinks: [],
    agents: [],
    channelMemberships: [],
    channelRemovals: [],
    savedMessages: [],
    pins: [],
    files: [],
    customEmoji: [],
    legalHolds: [],
    encryption: [],
    interactionAnswers: [],
    notificationSettings: defaultNotificationSettings,
    channelNotificationSettings: [],
    messages: [exportedMessage(at)],
    reactions: [],
    notifications: [],
    agentRuns: [ruleRun(at)],
    answerRatings: [],
    agentVersions: [],
    evaluationSets: [],
    evaluations: [],
    evaluationStarts: [],
    importedAccounts: [],
    deliveryChoice: [{ push: false, digestConfirmed: false }],
    pushSubscriptions: [],
    aiProviders: [],
    aiRules: [],
    aiEventRules: [],
    aiConfirmations: [],
    aiSummaries: [],
    skills: [],
    skillProposals: [],
    aiWorkspaceFiles: [],
    connectors: [],
    connectorConnections: [],
    connectorApps: [],
    agentWebhooks: [],
    meetingFeeds: [],
    followedCalls: [],
    drafts: [],
    scheduledMessages: [],
    messageProposals: [],
    reminders: [],
    agentInvocations: [],
    ownedAgentInvocations: [],
    agentConsents: [],
    agentPolicies: [],
    agentSwitches: [],
    agentNotices: [],
    agentEnvelopeOptIns: [],
    workflows: [],
    workflowVersions: [],
    ...noDocuments,
    ...noDataSets,
    workflowRuns: [],
    ...noTemplates,
    agentNotes: [],
    channelEntries: [],
    auditEvents: [],
  };
}

export const complianceHandlers = [
  http.get('/retention', ({ response }) => response(200).json(state.policy)),
  http.put('/retention', async ({ request, response }) => {
    const change = await request.json();
    if (change.notificationReadDays > change.notificationDays)
      return response('default').json(
        problem(422, 'notificationReadDays: at most notificationDays'),
        { status: 422 },
      );
    state.policy = { ...state.policy, ...change };
    mockRealtime.emit('public-channels', { type: 'retention.updated' });
    return response(200).json(state.policy);
  }),
  http.get('/channels/{channelId}/retention', ({ params, response }) =>
    response(200).json(channelRetention(params.channelId)),
  ),
  http.put('/channels/{channelId}/retention', async ({ params, request, response }) => {
    const { messageDays } = await request.json();
    const ws = state.policy.messageDays;
    if (ws !== 0 && messageDays > ws)
      return response('default').json(
        problem(422, `messageDays: at most the workspace's ${String(ws)}`),
        { status: 422 },
      );
    if (messageDays === 0) state.channels.delete(params.channelId);
    else state.channels.set(params.channelId, messageDays);
    mockRealtime.emit('channel:' + params.channelId, {
      type: 'channel.retention_updated',
      channelId: params.channelId,
    });
    return response(200).json(channelRetention(params.channelId));
  }),
  http.get('/me/export', ({ response }) =>
    response(200).json(exported(), {
      headers: { 'Content-Disposition': 'attachment; filename="aiyori-export.json"' },
    }),
  ),
  http.delete('/me', ({ response }) => {
    if (!mockSignedInRecently())
      return response('default').json(
        signInAgain('deleting the account needs a sign-in within the last 10 minutes'),
        { status: 403 },
      );
    mockDeleteAccount(mockAccounts()[0]?.id ?? '');
    return response(200).json({ kept: [] });
  }),
  http.delete('/users/{userId}', ({ params, response }) => {
    mockDeleteAccount(params.userId);
    return response(200).json({ kept: [] });
  }),
];
