// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Toolbar } from '@data-insights-ai/ui';
import { useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { makesCalls, useEditing } from '../editor';
import { maxWorkflowFile, readWorkflowFile, type WorkflowFile } from './workflowFile';
import './file.css';

/** Fills a new workflow's draft from an exported file. Nothing is created
 * until it is saved, so a person sees first what the workflow does, and
 * what it names that is not here. */
export function ImportFile({
  imported,
  onRead,
}: {
  /** Whether the draft came from a file. */
  imported: boolean;
  onRead: (file: WorkflowFile) => void;
}) {
  const { t } = useTranslation();
  const { definition, kinds } = useEditing();
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const [problem, setProblem] = useState<'unreadable' | 'tooLarge'>();
  const read = async (chosen: File) => {
    if (chosen.size > maxWorkflowFile) {
      setProblem('tooLarge');
      return;
    }
    // A file that went away since it was chosen cannot be read either.
    const file = readWorkflowFile(await chosen.text().catch(() => ''), kinds);
    setProblem(file ? undefined : 'unreadable');
    if (file) onRead(file);
  };
  return (
    <div>
      <Toolbar>
        <Button
          type="button"
          variant="secondary"
          aria-describedby={`${id}-hint`}
          onClick={() => {
            input.current?.click();
          }}
        >
          {t('workflows.file.import')}
        </Button>
        <span id={`${id}-hint`} className="hint">
          {t('workflows.file.importHint')}
        </span>
      </Toolbar>
      <div role="status" className="workflow-file-said">
        {problem && <p className="workflow-editor-problem">{t(`workflows.file.${problem}`)}</p>}
        {!problem && imported && (
          <p>
            {t('workflows.file.imported')}{' '}
            {makesCalls(definition, kinds) && t('workflows.file.confirmsCalls')}
          </p>
        )}
      </div>
      <input
        ref={input}
        type="file"
        accept="application/json,.json"
        aria-label={t('workflows.file.import')}
        hidden
        onChange={(event) => {
          const chosen = event.target.files?.[0];
          event.target.value = '';
          if (chosen) void read(chosen);
        }}
      />
    </div>
  );
}
