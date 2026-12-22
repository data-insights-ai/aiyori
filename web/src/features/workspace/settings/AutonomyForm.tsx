// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Fact, FactList, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ModeChoice } from '../../../ui/page/settings';
import type { WorkspaceChange, WorkspaceSettings } from '..';
import { useWorkspaceDraft, WorkspaceSettingsSection } from './SettingsForm';

type Autonomy = WorkspaceSettings['defaultAutonomy'];

const modes: readonly Autonomy[] = ['act', 'propose'];

const draftOf = (s: WorkspaceSettings) => ({ mode: s.defaultAutonomy, held: s.autonomyHeld });

const changeOf = (d: ReturnType<typeof draftOf>): WorkspaceChange => ({
  defaultAutonomy: d.mode,
  autonomyHeld: d.held,
});

/** The autonomy of channels whose owners chose none, and whether every
 * channel proposes whatever its owners chose (docs/explanation/documents-and-polls.md, "Autonomy"). */
export function AutonomyForm({ settings }: { settings: WorkspaceSettings }) {
  const { t } = useTranslation();
  const { draft, set, section } = useWorkspaceDraft(settings, draftOf, changeOf);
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
      {...section}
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
            set({ mode });
          }}
        />
        <Checkbox
          id="autonomy-held"
          label={t('workspace.autonomy.held')}
          description={t('workspace.autonomy.heldHint')}
          checked={draft.held}
          onChange={(event) => {
            set({ held: event.target.checked });
          }}
        />
      </Stack>
    </WorkspaceSettingsSection>
  );
}
