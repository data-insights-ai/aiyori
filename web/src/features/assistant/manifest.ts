// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Assistants in the app: their records on the Agents pages, the pages of
// Settings → AI and Administration → AI, a conversation's AI settings on
// its Agents tab, the mark on an answer an event rule
// started, translating a message, draft help in the composer, and their
// events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, movedRoute, settingsRoute } from '../../app/baseRoutes';
import { integrable } from '../integrations';
import type { FeatureManifest } from '../slots';
import { assistantEventKeys } from './realtime';

const assistantAgent = () => import('./setup/AssistantAgent');
const billingPage = () => import('./billing/BillingPage');
const billingLimits = () => import('./billing');
const rulesPage = () => import('./agentrules');
const proposalsPage = () => import('./skills/proposals');
const answerParts = () => import('./answerParts');

/** Settings → AI: the caller's rules for agents, the proposals of skills
 * that wait for the caller and their AI providers, after Agents in the
 * account's group; the assistants are on the Agents page (agentKinds). */
const settings = [
  {
    group: 'account',
    under: 'sections.ai',
    label: 'sections.agentRules',
    after: 'sections.agents',
    route: createRoute({
      getParentRoute: () => settingsRoute,
      path: 'ai/rules',
      component: lazyRouteComponent(rulesPage, 'MyAgentRulesPage'),
    }),
  },
  {
    group: 'account',
    under: 'sections.ai',
    label: 'sections.skillProposals',
    after: 'sections.agentRules',
    route: createRoute({
      getParentRoute: () => settingsRoute,
      path: 'ai/skill-proposals',
      component: lazyRouteComponent(proposalsPage, 'SkillProposalsPage'),
    }),
  },
  {
    group: 'account',
    under: 'sections.ai',
    label: 'sections.aiBilling',
    after: 'sections.skillProposals',
    route: createRoute({
      getParentRoute: () => settingsRoute,
      path: 'ai/providers',
      component: lazyRouteComponent(billingPage, 'MyAiBillingPage'),
    }),
  },
] as const;

/** Administration → AI, the organization group's last entry: the
 * workspace's rules for agents (instructions, rules, skills, connectors)
 * and its AI providers; the connectors feature adds the catalog. The
 * assistants are on Administration → Agents (agentKinds). */
const admin = [
  {
    group: 'organization',
    under: 'sections.ai',
    label: 'sections.agentRules',
    after: 'imports.title',
    route: createRoute({
      getParentRoute: () => adminRoute,
      path: 'ai/rules',
      component: lazyRouteComponent(rulesPage, 'OrganizationAgentRulesPage'),
    }),
  },
  {
    group: 'organization',
    under: 'sections.ai',
    label: 'sections.aiBilling',
    after: 'sections.connectors',
    route: createRoute({
      getParentRoute: () => adminRoute,
      path: 'ai/providers',
      component: lazyRouteComponent(billingPage, 'OrganizationAiBillingPage'),
    }),
  },
] as const;

export const assistant = {
  // The addresses the rules for agents and the AI providers replaced.
  routes: [
    movedRoute('/settings/ai/skills', '/settings/ai/rules'),
    movedRoute('/settings/ai/keys', '/settings/ai/providers'),
    movedRoute('/admin/ai/instructions', '/admin/ai/rules'),
    movedRoute('/admin/ai/skills', '/admin/ai/rules'),
    movedRoute('/admin/ai/keys', '/admin/ai/providers'),
  ],
  settings,
  agentKinds: [
    {
      kind: 'assistant',
      Dialog: lazyRouteComponent(assistantAgent, 'AssistantRecord'),
      New: lazyRouteComponent(assistantAgent, 'NewAssistantAction'),
      Detail: lazyRouteComponent(assistantAgent, 'AssistantDetail'),
      Lead: lazyRouteComponent(assistantAgent, 'AssistantsLead'),
    },
  ],
  admin,
  limits: [
    lazyRouteComponent(billingLimits, 'RunLimits'),
    lazyRouteComponent(billingLimits, 'MoneyLimits'),
  ],
  // A conversation's AI settings, on its Agents tab where integrations
  // may act.
  agentsTabParts: [
    {
      shown: (channel) => integrable(channel),
      Part: lazyRouteComponent(() => import('./channel/ChannelAiTab'), 'ChannelAiTab'),
    },
  ],
  messageParts: [
    {
      place: 'lead',
      Part: lazyRouteComponent(() => import('./translation'), 'MessageTranslation'),
    },
    {
      place: 'answer',
      Part: lazyRouteComponent(() => import('./rules/EventRuleMark'), 'AnswerRuleMark'),
    },
    {
      place: 'extras',
      Part: lazyRouteComponent(() => import('./aihooks/RuleReceipts'), 'RuleReceipts'),
    },
  ],
  answerParts: [
    { place: 'waiting', Part: lazyRouteComponent(answerParts, 'AnswerReview') },
    { place: 'waiting', Part: lazyRouteComponent(answerParts, 'AnswerConfirmation') },
    { place: 'done', Part: lazyRouteComponent(answerParts, 'AnswerRating') },
    { place: 'end', Part: lazyRouteComponent(answerParts, 'AnswerKept') },
  ],
  messageMenu: [
    {
      place: 'text',
      Part: lazyRouteComponent(() => import('./translation'), 'TranslateItems'),
    },
  ],
  composerActions: [() => import('./drafthelp/composerAction').then((m) => m.draftHelpAction)],
  realtime: { keys: assistantEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
