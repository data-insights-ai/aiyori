// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { type WorkspaceChange, useUpdateWorkspace } from '..';

/** A group of workspace settings: its facts, and its fields once Edit is
 * pressed, saved as one change; `also` saves what is not a setting, such
 * as the logo, after it. */
export function WorkspaceSettingsSection({
  title,
  facts,
  onEdit,
  change,
  also,
  children,
}: {
  title: string;
  facts: ReactNode;
  /** Starts the fields from the stored settings. */
  onEdit: () => void;
  change: () => WorkspaceChange;
  also?: { save: () => Promise<void>; pending: boolean; reset: () => void };
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const update = useUpdateWorkspace();
  return (
    <SettingsSection
      title={title}
      facts={facts}
      onEdit={() => {
        onEdit();
        update.reset();
        also?.reset();
      }}
      onSave={(done) => {
        update.mutate(change(), {
          onSuccess: () => {
            // A failed upload keeps the form open with its message.
            (also?.save() ?? Promise.resolve()).then(done, () => undefined);
          },
        });
      }}
      saving={update.isPending || also?.pending === true}
    >
      {children}
      <ErrorText error={update.error} invalid={t('workspace.invalid')} />
    </SettingsSection>
  );
}
