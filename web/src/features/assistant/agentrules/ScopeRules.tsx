// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ConnectorPanel } from '../../connectors';
import { HookPanel } from '../aihooks';
import { SkillPanel } from '../skills';
import { Above } from './Above';

type Words = Record<'hooks' | 'skills' | 'connectors', { label: string; note: string }>;

/** The words of one scope's collections. */
function useWords(scope: 'channel' | 'person' | 'agent', name: string): Words {
  const { t } = useTranslation();
  if (scope === 'channel')
    return {
      hooks: { label: t('hooks.of.channel', { name }), note: t('hooks.intro.channel') },
      skills: { label: t('skills.ofChannel', { channel: name }), note: t('skills.channelIntro') },
      connectors: {
        label: t('connectors.ofChannel', { channel: name }),
        note: t('connectors.channelIntro'),
      },
    };
  if (scope === 'agent')
    return {
      hooks: { label: t('hooks.of.assistant', { name }), note: t('hooks.intro.assistant') },
      skills: {
        label: t('skills.ofAssistant', { assistant: name }),
        note: t('skills.assistantIntro'),
      },
      connectors: {
        label: t('connectors.ofAssistant', { assistant: name }),
        note: t('connectors.assistantIntro'),
      },
    };
  return {
    hooks: { label: t('hooks.mine'), note: t('hooks.mineIntro') },
    skills: { label: t('skills.mine'), note: t('skills.mineIntro') },
    connectors: { label: t('connectors.mine'), note: t('connectors.mineIntro') },
  };
}

/**
 * The rules for agents of one channel, person or agent, on one page: what
 * stands above them, then its rules (hooks), skills and connectors. An
 * agent's instructions are in its own settings; a channel and a person
 * have none of their own.
 */
export function ScopeRules({
  scope,
  ownerId,
  name = '',
}: {
  scope: 'channel' | 'person' | 'agent';
  ownerId: string;
  /** The channel's or the agent's name. */
  name?: string;
}) {
  const words = useWords(scope, name);
  return (
    <Stack gap={24}>
      <Above scope={scope} />
      <HookPanel
        label={words.hooks.label}
        note={words.hooks.note}
        scope={scope}
        // A person's own rules are the caller's: the API takes no owner.
        {...(scope === 'person' ? {} : { ownerId })}
      />
      <SkillPanel
        label={words.skills.label}
        note={words.skills.note}
        scope={scope}
        ownerId={ownerId}
      />
      <ConnectorPanel
        label={words.connectors.label}
        note={words.connectors.note}
        scope={scope}
        ownerId={ownerId}
      />
    </Stack>
  );
}
