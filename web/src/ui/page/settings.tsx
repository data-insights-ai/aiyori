// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { DetailSection, DetailSectionForm } from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

/**
 * A group of settings, the one way every section and dialog saves them:
 * read first as facts, then Edit opens the fields in place with Cancel
 * and Save, and the focus returns to Edit. Its heading is an h3, under
 * a section's or a dialog's h2 unless `heading` says otherwise. `onEdit` starts the fields
 * from the stored values; `onSave` gets `done`, to call once saved.
 */
export function SettingsSection({
  title,
  heading = 3,
  editLabel,
  saveLabel,
  facts,
  onEdit,
  onSave,
  saving,
  children,
}: {
  title: string;
  heading?: 2 | 3 | 4;
  /** Edit's label, "Edit" unless the section says more. */
  editLabel?: string | undefined;
  saveLabel?: string | undefined;
  /** What is stored, in words. */
  facts: ReactNode;
  onEdit: () => void;
  onSave: (done: () => void) => void;
  saving: boolean;
  /** The fields and the error of the last attempt. */
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const [editing, setEditing] = useState(false);
  const done = () => {
    setEditing(false);
  };
  return (
    <DetailSection
      title={title}
      heading={heading}
      editLabel={editLabel ?? t('ui.edit')}
      editing={editing}
      onEdit={() => {
        onEdit();
        setEditing(true);
      }}
    >
      {facts}
      <DetailSectionForm
        saveLabel={saveLabel ?? t('ui.save')}
        cancelLabel={t('ui.cancel')}
        saving={saving}
        onCancel={done}
        onSubmit={() => {
          onSave(done);
        }}
      >
        {children}
      </DetailSectionForm>
    </DetailSection>
  );
}
