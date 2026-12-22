// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Fact, FactList, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ModeChoice } from '../../../ui/page/settings';
import type { WorkspaceSettings } from '..';
import { WorkspaceSettingsSection } from './SettingsForm';

type Autonomy = WorkspaceSettings['defaultAutonomy'];

const modes: readonly Autonomy[] = ['act', 'propose'];

const draftOf = (s: WorkspaceSettings) => ({ mode: s.defaultAutonomy, held: s.autonomyHeld });

/** The autonomy of channels whose owners chose none, and whether every
 * channel proposes whatever its owners chose (docs/explanation/documents-and-polls.md, "Autonomy"). */
export function AutonomyForm({ settings }: { settings: WorkspaceSettings }) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState(() => draftOf(settings));
  return (
    <WorkspaceSettingsSection
      title={t('workspace.autonomy.title')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('workspace.autonomy.default')}>
            {t(`chat.autonomy.${settings.defaultAutonomy}`)}
          </Fact>
          <Fact label={t('workspace.autonomy.held')}>
            {t(settings.autonomyHeld ? 'chat.settings.yes' : 'chat.settings.no')}
          </Fact>
        </FactList>
      }
      onEdit={() => {
        setDraft(draftOf(settings));
      }}
      change={() => ({ defaultAutonomy: draft.mode, autonomyHeld: draft.held })}
    >
      <Stack variant="form">
        <ModeChoice
          name="default-autonomy"
          legend={t('workspace.autonomy.default')}
          label={(m) => t(`chat.autonomy.${m}`)}
          hint={(m) => t(`workspace.autonomy.${m}Hint`)}
          modes={modes}
          value={draft.mode}
          onChange={(mode) => {
            setDraft((d) => ({ ...d, mode }));
          }}
        />
        <Checkbox
          id="autonomy-held"
          label={t('workspace.autonomy.held')}
          description={t('workspace.autonomy.heldHint')}
          checked={draft.held}
          onChange={(event) => {
            setDraft((d) => ({ ...d, held: event.target.checked }));
          }}
        />
      </Stack>
    </WorkspaceSettingsSection>
  );
}
