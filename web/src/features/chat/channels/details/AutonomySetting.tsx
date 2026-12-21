// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Panel } from '@data-insights-ai/ui';
import { type ReactNode, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../../ui/ErrorText';
import { ModeChoice, SettingsSection } from '../../../../ui/page/settings';
import { useWorkspaceSettings } from '../../../workspace';
import type { Channel } from '../..';
import { useUpdateChannel } from './settingsQueries';

type Autonomy = NonNullable<Channel['autonomy']>;
type Choice = Autonomy | 'workspace';

const choices: readonly Choice[] = ['workspace', 'act', 'propose'];

/**
 * Whether what assistants and workflows change in a channel counts at
 * once or waits for a person (docs/explanation/documents-and-polls.md, "Autonomy"). Owners and admins
 * choose (Edit, then Save: WCAG 3.2.2), everyone else reads it; a
 * workspace its admins hold to propose shows it locked, with why. A
 * direct conversation has none, an end-to-end encrypted channel nothing
 * automation could write.
 */
export function AutonomySetting({ channel, manage }: { channel: Channel; manage: boolean }) {
  const { t } = useTranslation();
  const settings = useWorkspaceSettings();
  if (channel.kind === 'direct' || channel.encrypted || !settings.data) return null;
  const held = settings.data.autonomyHeld;
  const fallback = settings.data.defaultAutonomy;
  const facts = <AutonomyFacts own={channel.autonomy} fallback={fallback} held={held} />;
  if (held || !manage || channel.archived)
    return (
      <Panel title={t('chat.autonomy.title')} heading={3}>
        {facts}
      </Panel>
    );
  return <AutonomySection channel={channel} fallback={fallback} facts={facts} />;
}

/** The autonomy in effect, in words, and what it means. */
function AutonomyFacts({
  own,
  fallback,
  held,
}: {
  own: Autonomy | undefined;
  fallback: Autonomy;
  held: boolean;
}) {
  const { t } = useTranslation();
  const mode = held ? 'propose' : (own ?? fallback);
  const value = held || own ? t(`chat.autonomy.${mode}`) : t(`chat.autonomy.workspace_${mode}`);
  return (
    <>
      <FactList layout="stacked">
        <Fact label={t('chat.autonomy.label')}>{value}</Fact>
      </FactList>
      <p>{t(`chat.autonomy.${mode}Hint`)}</p>
      {held && <p>{t('chat.autonomy.held')}</p>}
    </>
  );
}

function AutonomySection({
  channel,
  fallback,
  facts,
}: {
  channel: Channel;
  fallback: Autonomy;
  facts: ReactNode;
}) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateChannel(channel.id);
  const stored: Choice = channel.autonomy ?? 'workspace';
  const [choice, setChoice] = useState<Choice>(stored);
  return (
    <SettingsSection
      title={t('chat.autonomy.title')}
      facts={facts}
      onEdit={() => {
        setChoice(stored);
        update.reset();
      }}
      onSave={(done) => {
        update.mutate(choice === stored ? {} : { autonomy: choice }, { onSuccess: done });
      }}
      saving={update.isPending}
    >
      <ModeChoice
        name={`${id}-autonomy`}
        legend={t('chat.autonomy.label')}
        label={(m) =>
          m === 'workspace' ? t(`chat.autonomy.workspace_${fallback}`) : t(`chat.autonomy.${m}`)
        }
        hint={(m) => t(`chat.autonomy.${m === 'workspace' ? 'workspace' : m}Hint`)}
        modes={choices}
        value={choice}
        onChange={setChoice}
      />
      <ErrorText error={update.error} />
    </SettingsSection>
  );
}
