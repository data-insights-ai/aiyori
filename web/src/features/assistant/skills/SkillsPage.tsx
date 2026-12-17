// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ScopeTabs } from '../../../ui/lists/ScopeTabs';
import { ChannelsNote, useOwnAssistants, OneOf, useAssistants } from '..';
import { SkillPanel } from './SkillPanel';
import { ProposalsNote } from './proposals';
import { useNames } from '../../people/directory';

/** /settings/ai/skills: the caller's own skills and those of their own
 * assistants, one assistant at a time; a channel's are on its Agents tab. */
export function MySkillsPage() {
  const { t } = useTranslation();
  const { me, assistants } = useOwnAssistants();
  return (
    <Stack>
      <ProposalsNote />
      <ScopeTabs scopes={['mine', 'assistant']}>
        {(scope) =>
          scope === 'mine' ? (
            me && (
              <SkillPanel
                label={t('skills.mine')}
                note={t('skills.mineIntro')}
                scope="person"
                ownerId={me.id}
              />
            )
          ) : (
            <OneOf kind="assistant" label={t('skills.ownAssistant')} choices={assistants}>
              {(id, picker) => (
                <SkillPanel
                  key={id}
                  label={t('skills.ofAssistant', {
                    assistant: assistants.find((c) => c.id === id)?.name ?? '',
                  })}
                  note={t('skills.assistantIntro')}
                  scope="assistant"
                  ownerId={id}
                  picker={picker}
                />
              )}
            </OneOf>
          )
        }
      </ScopeTabs>
      <ChannelsNote admin={false} />
    </Stack>
  );
}

/** /admin/ai/skills: the organization's skills, every assistant's and
 * every person's; a channel's are on its Agents tab. */
export function OrganizationSkillsPage() {
  const { t } = useTranslation();
  const person = useNames();
  const assistants = (useAssistants().data ?? []).map((a) => ({ id: a.id, name: a.displayName }));
  const assistantName = new Map(assistants.map((a) => [a.id, a.name]));
  return (
    <Stack>
      <ProposalsNote />
      <ScopeTabs scopes={['organization', 'assistant', 'people']}>
        {(scope) => {
          if (scope === 'organization')
            return (
              <SkillPanel
                label={t('skills.organization')}
                note={t('skills.organizationIntro')}
                scope="organization"
              />
            );
          if (scope === 'assistant')
            return (
              <SkillPanel
                label={t('skills.assistants')}
                note={t('skills.assistantsIntro')}
                scope="assistant"
                owners={assistants}
                ownerLabel={t('skills.assistant')}
                ownerName={(id) => assistantName.get(id) ?? ''}
              />
            );
          return (
            <SkillPanel
              label={t('skills.people')}
              note={t('skills.peopleIntro')}
              scope="person"
              ownerName={person}
              upload={false}
            />
          );
        }}
      </ScopeTabs>
      <ChannelsNote admin />
    </Stack>
  );
}
