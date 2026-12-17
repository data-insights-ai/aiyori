// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextArea } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import type { Workflow } from '../queries';
import { useStartRun } from './actions';

/** Starts a run of a workflow whose trigger is a command, with the input
 * its steps read as {{trigger.text}}; the run then opens. */
export function StartRun({
  workflow,
  onStarted,
  onClose,
}: {
  workflow: Workflow;
  onStarted: (runId: string) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [text, setText] = useState('');
  const start = useStartRun(workflow);
  return (
    <FormDialog
      eyebrow={t('workflows.record.eyebrow')}
      title={t('workflows.start.title', { name: workflow.name })}
      submitLabel={t('workflows.start.submit')}
      pending={start.isPending}
      onClose={onClose}
      onSubmit={() => {
        start.mutate(text.trim(), {
          onSuccess: (run) => {
            onStarted(run.id);
          },
        });
      }}
    >
      <TextArea
        id={`${id}-text`}
        label={t('workflows.start.text')}
        hint={t('workflows.start.textHint')}
        value={text}
        maxLength={4000}
        onChange={(event) => {
          setText(event.target.value);
        }}
      />
      <ErrorText error={start.error} conflict={t('workflows.start.conflict')} />
    </FormDialog>
  );
}
