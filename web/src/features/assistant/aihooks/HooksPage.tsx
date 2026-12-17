// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ScopeTabs } from '../../../ui/lists/ScopeTabs';
import { useMe } from '../../identity';
import { ChannelsNote, OneOf, type OwnerChoice, useAssistants } from '..';
import { TrustPolicyPanel } from '../trust';
import { HookPanel } from './HookPanel';

/** /settings/ai/rules: the caller's own rules, which hold in their
 * direct conversations with assistants, and those of their own
 * assistants; a channel's are on its Agents tab. */
export function MyAiHooksPage() {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const mine = (useAssistants().data ?? []).filter(
    (a) => a.ownerId !== undefined && a.ownerId === me,
  );
  return (
    <Stack>
      <ScopeTabs scopes={['mine', 'assistant']}>
        {(scope) =>
          scope === 'mine' ? (
            <HookPanel label={t('hooks.mine')} note={t('hooks.mineIntro')} scope="person" />
          ) : (
            <AssistantRules choices={mine.map((a) => ({ id: a.id, name: a.displayName }))} />
          )
        }
      </ScopeTabs>
      <ChannelsNote admin={false} />
    </Stack>
  );
}

/** /admin/ai/rules: the organization's rules, which run first in every
 * run, and those of every assistant; a channel's are on its Agents tab. */
export function OrganizationAiHooksPage() {
  const { t } = useTranslation();
  const all = useAssistants().data ?? [];
  return (
    <Stack>
      <ScopeTabs scopes={['organization', 'assistant']}>
        {(scope) =>
          scope === 'organization' ? (
            <Stack gap={24}>
              <TrustPolicyPanel />
              <HookPanel
                label={t('hooks.organization')}
                note={t('hooks.organizationIntro')}
                scope="organization"
              />
            </Stack>
          ) : (
            <AssistantRules choices={all.map((a) => ({ id: a.id, name: a.displayName }))} />
          )
        }
      </ScopeTabs>
      <ChannelsNote admin />
    </Stack>
  );
}
/** The rules of one assistant, picked in the toolbar. */
function AssistantRules({ choices }: { choices: OwnerChoice[] }) {
  const { t } = useTranslation();
  return (
    <OneOf kind="assistant" label={t('hooks.pick.assistant')} choices={choices}>
      {(id, picker) => (
        <HookPanel
          key={id}
          label={t('hooks.of.assistant', {
            name: choices.find((c) => c.id === id)?.name ?? '',
          })}
          note={t('hooks.intro.assistant')}
          scope="assistant"
          ownerId={id}
          picker={picker}
        />
      )}
    </OneOf>
  );
}
