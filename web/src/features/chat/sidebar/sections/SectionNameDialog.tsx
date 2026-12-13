// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

/** Names a new section of one's own, or renames one. */
export function SectionNameDialog({
  title,
  start = '',
  onSave,
  onClose,
}: {
  title: string;
  start?: string;
  onSave: (name: string) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [name, setName] = useState(start);
  return (
    <Dialog
      open
      onClose={onClose}
      title={title}
      closeLabel={t('chat.thread.close')}
      placement="center"
      size="sm"
      onSubmit={(event) => {
        event.preventDefault();
        const trimmed = name.trim();
        if (trimmed === '') return;
        onSave(trimmed);
        onClose();
      }}
    >
      <TextField
        id={`${id}-name`}
        label={t('sidebar.name')}
        value={name}
        maxLength={80}
        required
        onChange={(event) => {
          setName(event.target.value);
        }}
      />
      <DialogFooter>
        <Button variant="secondary" onClick={onClose}>
          {t('chat.message.cancel')}
        </Button>
        <Button type="submit">{t('sidebar.save')}</Button>
      </DialogFooter>
    </Dialog>
  );
}
