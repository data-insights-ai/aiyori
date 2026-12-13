// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Assistants in the app: the pages of Settings → AI and Administration →
// AI, a conversation's AI tab, the mark on an answer an event rule
// started, translating a message, draft help in the composer, and their
// events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, settingsRoute } from '../../app/baseRoutes';
import { integrable } from '../integrations';
import type { FeatureManifest } from '../slots';
import { assistantEventKeys } from './realtime';

const assistantsPage = () => import('./setup/AssistantsPage');
const billingPage = () => import('./billing/BillingPage');
const hooksPage = () => import('./aihooks/HooksPage');
const skillsPage = () => import('./skills/SkillsPage');
const proposalsPage = () => import('./skills/proposals');
const answerParts = () => import('./answerParts');

/** Settings → AI: the caller's own assistants, skills, the proposals of
 * skills that wait for the caller, rules and keys,
 * after the notifications in the account's group. */
const settings = [
  {
    group: 'account',
    under: 'sections.ai',
    label: 'sections.assistants',
    after: 'sections.settings.notifications',
    route: createRoute({
      getParentRoute: () => settingsRoute,
      path: 'ai/assistants',
      component: lazyRouteComponent(assistantsPage, 'MyAssistantsPage'),
    }),
  },
  {
    group: 'account',
    under: 'sections.ai',
    label: 'sections.skills',
    after: 'sections.assistants',
    route: createRoute({
      getParentRoute: () => settingsRoute,
      path: 'ai/skills',
      component: lazyRouteComponent(skillsPage, 'MySkillsPage'),
    }),
  },
  {
    group: 'account',
    under: 'sections.ai',
    label: 'sections.skillProposals',
    after: 'sections.skills',
    route: createRoute({
      getParentRoute: () => settingsRoute,
      path: 'ai/skill-proposals',
      component: lazyRouteComponent(proposalsPage, 'SkillProposalsPage'),
    }),
  },
  {
    group: 'account',
    under: 'sections.ai',
    label: 'sections.aiHooks',
    after: 'sections.skillProposals',
    route: createRoute({
      getParentRoute: () => settingsRoute,
      path: 'ai/rules',
      component: lazyRouteComponent(hooksPage, 'MyAiHooksPage'),
    }),
  },
  {
    group: 'account',
    under: 'sections.ai',
    label: 'sections.aiBilling',
    after: 'sections.aiHooks',
    route: createRoute({
      getParentRoute: () => settingsRoute,
      path: 'ai/keys',
      component: lazyRouteComponent(billingPage, 'MyAiBillingPage'),
    }),
  },
] as const;

/** Administration → AI, the organization group's last entry: the
 * organization's assistants, instructions, skills, rules and keys; the
 * connectors feature adds the catalog. */
const admin = [
  {
    group: 'organization',
    under: 'sections.ai',
    label: 'sections.assistants',
    after: 'imports.title',
    route: createRoute({
      getParentRoute: () => adminRoute,
      path: 'ai/assistants',
      component: lazyRouteComponent(assistantsPage, 'OrganizationAssistantsPage'),
    }),
  },
  {
    group: 'organization',
    under: 'sections.ai',
    label: 'sections.instructions',
    after: 'sections.assistants',
    route: createRoute({
      getParentRoute: () => adminRoute,
      path: 'ai/instructions',
      component: lazyRouteComponent(
        () => import('./instructions/InstructionsPage'),
        'InstructionsPage',
      ),
    }),
  },
  {
    group: 'organization',
    under: 'sections.ai',
    label: 'sections.skills',
    after: 'sections.instructions',
    route: createRoute({
      getParentRoute: () => adminRoute,
      path: 'ai/skills',
      component: lazyRouteComponent(skillsPage, 'OrganizationSkillsPage'),
    }),
  },
  {
    group: 'organization',
    under: 'sections.ai',
    label: 'sections.aiHooks',
    after: 'sections.skills',
    route: createRoute({
      getParentRoute: () => adminRoute,
      path: 'ai/rules',
      component: lazyRouteComponent(hooksPage, 'OrganizationAiHooksPage'),
    }),
  },
  {
    group: 'organization',
    under: 'sections.ai',
    label: 'sections.aiBilling',
    after: 'sections.connectors',
    route: createRoute({
      getParentRoute: () => adminRoute,
      path: 'ai/keys',
      component: lazyRouteComponent(billingPage, 'OrganizationAiBillingPage'),
    }),
  },
] as const;

export const assistant = {
  settings,
  admin,
  channelTabs: [
    {
      id: 'ai',
      label: 'chat.details.ai',
      shown: (channel) => integrable(channel),
      Tab: lazyRouteComponent(() => import('./channel/ChannelAiTab'), 'ChannelAiTab'),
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
