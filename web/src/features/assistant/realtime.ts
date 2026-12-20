// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { holdingKey } from '../../realtime/holding';
import { assistantKeys, billingKeys, modelsKey, skillKeys, skillProposalKeys } from './queries';
import { assistantTaskKeys } from './tasks';

/** The queries an assistants event makes stale; undefined for other events. */
export function assistantEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  // A renamed account is news to the assistants' list only when it is one.
  if (event.type === 'profile.updated' && event.userId)
    return [holdingKey(assistantKeys.list, event.userId)];
  const keys =
    ownEvents(event) ??
    feedbackEvents(event) ??
    connectorEvents[event.type] ??
    settingsEvents[event.type];
  return capabilityEvents.has(event.type) ? [...(keys ?? []), assistantKeys.allCapabilities] : keys;
}

/** What an assistant can do is made of its settings, the organization's
 * instructions, the rules, the skills and the connectors with the
 * person's connections: a change of any makes it stale. */
const capabilityEvents = new Set([
  'assistants.changed',
  'assistant_instructions.changed',
  'hook.changed',
  'assistant_trust_policy.changed',
  'skill.updated',
  'connector_server.updated',
  'connector.updated',
  'connector_connection.updated',
]);

/** One of the person's tool calls that wait for them, on their user topic;
 * a command's answer; a skill's change makes the lists stale, the skill
 * and the proposals, which go with a deleted skill; a proposal's the
 * proposals; a key's the lists of keys and the model list, which marks
 * the providers with a key; a channel's event rule that channel's rules. */
function ownEvents(event: RealtimeEvent): QueryKey[] | undefined {
  switch (event.type) {
    case 'assistant.confirmation.updated':
      return [assistantKeys.confirmations];
    case 'command.answer.updated':
      return event.answerId ? [assistantKeys.commandAnswer(event.answerId)] : [];
    case 'skill.updated':
      return event.skillId
        ? [skillKeys.lists, skillKeys.one(event.skillId), skillProposalKeys.all]
        : [skillKeys.all, skillProposalKeys.all];
    case 'skill_proposal.updated':
      return [skillProposalKeys.all];
    case 'assistant-tasks.changed':
      return [assistantTaskKeys];
    case 'ai_key.updated':
      return [billingKeys.allKeys, modelsKey];
    case 'event_rule.updated':
      return [
        event.ownerId ? assistantKeys.eventRules(event.ownerId) : ['assistant', 'event-rules'],
      ];
    // Left: the channel's event rules and its AI providers are no longer heard of.
    case 'channel.stale':
      return event.channelId
        ? [assistantKeys.eventRules(event.channelId), billingKeys.allKeys, modelsKey]
        : [];
    default:
      return undefined;
  }
}

/** A rating makes the rater's rating of that answer stale, a change of
 * an assistant's results its versions; an evaluation or a set, the
 * assistant's evaluations or sets. Undefined for other events. */
function feedbackEvents(event: RealtimeEvent): QueryKey[] | undefined {
  const owner = event.ownerId;
  switch (event.type) {
    case 'answer.rated':
      return [event.answerId ? assistantKeys.rating(event.answerId) : assistantKeys.ratings];
    case 'assistant_results.updated':
      return [
        event.assistantId ? assistantKeys.versions(event.assistantId) : ['assistant', 'versions'],
      ];
    case 'evaluation.updated':
      return [owner ? assistantKeys.evaluations(owner) : ['assistant', 'evaluations']];
    case 'evaluation_set.updated':
      return [owner ? assistantKeys.evaluationSets(owner) : ['assistant', 'evaluation-sets']];
    default:
      return undefined;
  }
}

/** A connector's change brings skills (its import) or takes them (its
 * removal, which connector.updated tells, or its catalog entry's): the
 * skills go stale with it. */
const connectorEvents: Partial<Record<string, QueryKey[]>> = {
  'connector_server.updated': [skillKeys.all],
  'connector.updated': [skillKeys.lists],
};

/** What admins and managers set: the assistants (an assistant is an
 * account, so a new or renamed account too), the organization's
 * instructions, the hooks of every scope, the billing policy with the
 * people's limits and the search model, and the usage a finished run adds
 * to. */
const settingsEvents: Partial<Record<string, QueryKey[]>> = {
  'assistants.changed': [assistantKeys.list],
  'assistant_instructions.changed': [assistantKeys.instructions],
  'assistant_trust_policy.changed': [assistantKeys.trustPolicy],
  'profile.updated': [assistantKeys.list],
  'account.created': [assistantKeys.list],
  'hook.changed': [assistantKeys.allHooks],
  'billing.changed': [billingKeys.policy, billingKeys.personLimits, billingKeys.search, modelsKey],
  'ai_usage.changed': [billingKeys.allUsage, billingKeys.runUse],
};
