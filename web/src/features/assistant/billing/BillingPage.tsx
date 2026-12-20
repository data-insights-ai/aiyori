// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Panel, Select, Stack } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ScopeTabs } from '../../../ui/lists/ScopeTabs';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { type AiBillingPolicy, useAiBilling, useSetAiBilling } from './billingQueries';
import { ChannelsNote, type UsageGrouping, useChannelChoices } from '..';
import { ProviderPanel } from './ProviderPanel';
import { PersonLimitsPanel } from './PersonLimitsPanel';
import { SearchPanel } from './SearchPanel';
import { UsagePanel } from './UsagePanel';
import { useNames } from '../../people/directory';

const policies: AiBillingPolicy[] = ['organization', 'channel_and_user', 'mixed'];

/** Words for a usage row's person or channel. */
function useNamer(channels: { get: (id: string) => string | undefined }) {
  const { t } = useTranslation();
  const person = useNames();
  return (by: UsageGrouping, id: string) =>
    by === 'person' ? person(id) : channels.get(id) || t('billing.usage.otherConversation');
}

/** /settings/ai/providers: who pays, the caller's own keys and their usage;
 * a channel's keys are on its Agents tab. */
export function MyAiBillingPage() {
  const { t } = useTranslation();
  const { names } = useChannelChoices(false);
  const name = useNamer(names);
  return (
    <Stack gap={32}>
      <PolicyPanel />
      <ProviderPanel
        label={t('billing.keys.mine')}
        note={t('billing.keys.mineIntro')}
        scope="person"
      />
      <UsagePanel
        title={t('billing.usage.mine')}
        intro={t('billing.usage.mineIntro')}
        groupings={['model', 'channel']}
        name={name}
      />
      <ChannelsNote admin={false} />
    </Stack>
  );
}

/** /admin/ai/providers: the organization with the policy, its keys, the
 * workspace search's model and everyone's usage; then the people's own
 * limits. A channel's keys are on its Agents tab. */
export function OrganizationAiBillingPage() {
  const { t } = useTranslation();
  const { names } = useChannelChoices(true);
  const name = useNamer(names);
  return (
    <Stack>
      <ScopeTabs scopes={['organization', 'people']}>
        {(scope) =>
          scope === 'organization' ? (
            <Stack gap={32}>
              <PolicySection />
              <ProviderPanel
                label={t('billing.keys.organization')}
                note={t('billing.keys.organizationIntro')}
                scope="organization"
              />
              <SearchPanel />
              <UsagePanel
                title={t('billing.usage.all')}
                intro={t('billing.usage.allIntro')}
                groupings={['person', 'channel', 'model']}
                name={name}
              />
            </Stack>
          ) : (
            <PersonLimitsPanel />
          )
        }
      </ScopeTabs>
      <ChannelsNote admin />
    </Stack>
  );
}

/** The policy in words, for a member. */
function PolicyPanel() {
  const { t } = useTranslation();
  const policy = useAiBilling();
  return (
    <Panel title={t('billing.policy.title')} heading={3}>
      <ErrorText error={policy.error} />
      {policy.data && <p>{t(`billing.policy.explain.${policy.data}`)}</p>}
    </Panel>
  );
}

/** The policy in words, changed with Edit, for admins. */
function PolicySection() {
  const { t } = useTranslation();
  const id = useId();
  const policy = useAiBilling();
  const set = useSetAiBilling();
  const [choice, setChoice] = useState<AiBillingPolicy>('organization');
  return (
    <SettingsSection
      title={t('billing.policy.title')}
      editLabel={policy.data ? t('billing.policy.edit') : ''}
      saveLabel={t('billing.policy.save')}
      facts={
        <>
          <ErrorText error={policy.error} />
          {policy.data && <p>{t(`billing.policy.explain.${policy.data}`)}</p>}
        </>
      }
      onEdit={() => {
        if (policy.data) setChoice(policy.data);
        set.reset();
      }}
      onSave={(done) => {
        set.mutate(choice, { onSuccess: done });
      }}
      saving={set.isPending}
    >
      <Select
        id={`${id}-policy`}
        label={t('billing.policy.label')}
        hint={t(`billing.policy.explain.${choice}`)}
        value={choice}
        onChange={(event) => {
          setChoice(event.target.value as AiBillingPolicy);
        }}
      >
        {policies.map((p) => (
          <option key={p} value={p}>
            {t(`billing.policy.name.${p}`)}
          </option>
        ))}
      </Select>
      <ErrorText error={set.error} />
    </SettingsSection>
  );
}
