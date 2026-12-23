// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { onlyEdited, SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { type WorkspaceChange, type WorkspaceSettings, useUpdateWorkspace } from '..';

/** The draft of a group of workspace settings: the values as edited, and
 * what WorkspaceSettingsSection starts and saves them with. The change is
 * what the person edited, so another admin's of the same group stays. */
export function useWorkspaceDraft<D extends object>(
  settings: WorkspaceSettings,
  draftOf: (settings: WorkspaceSettings) => D,
  changeOf: (draft: D) => WorkspaceChange,
) {
  const [base, setBase] = useState(settings);
  const [draft, setDraft] = useState(() => draftOf(settings));
  return {
    draft,
    set: (patch: Partial<D>) => {
      setDraft((d) => ({ ...d, ...patch }));
    },
    section: {
      onEdit: () => {
        setBase(settings);
        setDraft(draftOf(settings));
      },
      change: () => onlyEdited(draftOf, changeOf)(draft, base),
    },
  };
}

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
        const saved = () => {
          // A failed upload keeps the form open with its message.
          (also?.save() ?? Promise.resolve()).then(done, () => undefined);
        };
        const edited = change();
        if (Object.keys(edited).length === 0) saved();
        else update.mutate(edited, { onSuccess: saved });
      }}
      saving={update.isPending || also?.pending === true}
    >
      {children}
      <ErrorText error={update.error} invalid={t('workspace.invalid')} />
    </SettingsSection>
  );
}
