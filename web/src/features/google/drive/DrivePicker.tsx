// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Dialog, TextField } from '@data-insights-ai/ui';
import { FileText } from 'lucide-react';
import { useId, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { useSettled } from '../../../ui/settled';
import { ErrorText } from '../../../ui/ErrorText';
import { type DriveFile, useDriveSearch } from './driveQueries';
import { PickList } from '../PickList';
import './drive.css';

/** Finds a file in the person's Google Drive and gives it to `onPick`:
 * the most recently changed first, then those whose name or text holds
 * the words typed. In a portal: the composer is a form, and a form inside
 * a form submits the outer one. */
export function DrivePicker({
  onClose,
  onPick,
}: {
  onClose: () => void;
  onPick: (file: DriveFile) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [q, setQ] = useState('');
  const settled = useSettled(q.trim());
  const search = useDriveSearch(settled, true);
  const files = search.data ?? [];
  return createPortal(
    <Dialog
      open
      onClose={onClose}
      title={t('google.drive.pickTitle')}
      placement="center"
      size="md"
      closeLabel={t('google.drive.cancel')}
      onSubmit={(event) => {
        event.preventDefault();
        event.stopPropagation();
      }}
    >
      <TextField
        id={id}
        type="search"
        label={t('google.drive.search')}
        labelTrack="prose"
        value={q}
        maxLength={200}
        onChange={(event) => {
          setQ(event.target.value);
        }}
      />
      <ErrorText error={search.error} />
      <PickList
        items={files}
        status={
          search.isFetching
            ? t('google.drive.searching')
            : t('google.drive.found', { count: files.length })
        }
        icon={<FileText aria-hidden />}
        label={(f) =>
          f.owner ? t('google.drive.fileBy', { name: f.name, owner: f.owner }) : f.name
        }
        onPick={onPick}
        onClose={onClose}
      />
    </Dialog>,
    document.body,
  );
}
