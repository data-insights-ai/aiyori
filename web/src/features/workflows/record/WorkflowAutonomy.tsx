// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Panel } from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { ModeChoice, SettingsSection } from '../../../ui/page/settings';
import type { Workflow } from '../queries';
import { useSetAutonomy } from './actions';

type Autonomy = Workflow['autonomy'];

const modes: readonly Autonomy[] = ['act', 'propose'];

/**
 * A workflow's own autonomy (docs/explanation/workflows.md, "Autonomy"): act follows the
 * autonomy of the channel it writes in, propose makes what it writes a
 * proposal everywhere. Its managers change it (Edit, then Save), everyone
 * else reads it.
 */
export function WorkflowAutonomy({ workflow }: { workflow: Workflow }) {
  const { t } = useTranslation();
  const facts = (
    <>
      <FactList layout="stacked">
        <Fact label={t('workflows.autonomy.label')}>
          {t(`workflows.autonomy.${workflow.autonomy}`)}
        </Fact>
      </FactList>
      <p>{t(`workflows.autonomy.${workflow.autonomy}Hint`)}</p>
    </>
  );
  if (!workflow.manageable)
    return (
      <Panel title={t('workflows.autonomy.title')} heading={3}>
        {facts}
      </Panel>
    );
  return <AutonomySection workflow={workflow} facts={facts} />;
}

function AutonomySection({ workflow, facts }: { workflow: Workflow; facts: ReactNode }) {
  const { t } = useTranslation();
  const save = useSetAutonomy(workflow);
  const [mode, setMode] = useState<Autonomy>(workflow.autonomy);
  return (
    <SettingsSection
      title={t('workflows.autonomy.title')}
      // The dialog's Edit is the workflow's; this one names what it edits.
      editLabel={t('workflows.autonomy.edit')}
      facts={facts}
      onEdit={() => {
        setMode(workflow.autonomy);
        save.reset();
      }}
      onSave={(done) => {
        if (mode === workflow.autonomy) done();
        else save.mutate(mode, { onSuccess: done });
      }}
      saving={save.isPending}
    >
      <ModeChoice
        name={`workflow-autonomy-${workflow.id}`}
        legend={t('workflows.autonomy.label')}
        label={(m) => t(`workflows.autonomy.${m}`)}
        hint={(m) => t(`workflows.autonomy.${m}Hint`)}
        modes={modes}
        value={mode}
        onChange={setMode}
      />
      <ErrorText error={save.error} conflict={t('workflows.record.conflict')} />
    </SettingsSection>
  );
}
