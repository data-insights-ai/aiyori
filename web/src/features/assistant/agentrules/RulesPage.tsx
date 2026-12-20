// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ScopeTabs } from '../../../ui/lists/ScopeTabs';
import { ConnectorPanel } from '../../connectors';
import { useMe } from '../../identity';
import { useNames } from '../../people/directory';
import { HookPanel } from '../aihooks';
import { OrganizationInstructions } from '../instructions';
import { SkillPanel } from '../skills';
import { ProposalsNote } from '../skills/proposals';
import { TrustPolicyPanel } from '../trust';
import { ChannelsNote } from '..';
import { Above } from './Above';
import { ScopeRules } from './ScopeRules';

/** /settings/ai/rules: the caller's own rules for agents, which hold in
 * their direct conversations with agents. A channel's are in its
 * details, an agent's in its dialog. */
export function MyAgentRulesPage() {
  const me = useMe().data;
  return (
    <Stack gap={24}>
      <ProposalsNote />
      {me && <ScopeRules scope="person" ownerId={me.id} />}
      <ChannelsNote admin={false} />
    </Stack>
  );
}

/** /admin/ai/rules: the workspace's rules for agents, which hold in every
 * run after Aiyori's own: its instructions, rules, skills and connectors;
 * and the skills people keep for themselves. A channel's are in its
 * details, an agent's in its dialog. */
export function OrganizationAgentRulesPage() {
  const { t } = useTranslation();
  const person = useNames();
  return (
    <Stack>
      <ProposalsNote />
      <ScopeTabs scopes={['organization', 'people']}>
        {(scope) =>
          scope === 'organization' ? (
            <Stack gap={24}>
              <Above scope="organization" />
              <OrganizationInstructions manage />
              <TrustPolicyPanel />
              <HookPanel
                label={t('hooks.organization')}
                note={t('hooks.organizationIntro')}
                scope="organization"
              />
              <SkillPanel
                label={t('skills.organization')}
                note={t('skills.organizationIntro')}
                scope="organization"
              />
              <ConnectorPanel
                label={t('connectors.organization')}
                note={t('connectors.organizationIntro')}
                scope="organization"
              />
            </Stack>
          ) : (
            <SkillPanel
              label={t('skills.people')}
              note={t('skills.peopleIntro')}
              scope="person"
              ownerName={person}
              upload={false}
            />
          )
        }
      </ScopeTabs>
      <ChannelsNote admin />
    </Stack>
  );
}
