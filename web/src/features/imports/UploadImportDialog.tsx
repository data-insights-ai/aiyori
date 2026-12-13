// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter, FileField, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { useUploadImport } from './importQueries';

/** The largest archive the server takes; an instance may set less, and
 * the server says so. */
const maxArchiveBytes = 2 * 1024 ** 3;

/** Uploads a Mattermost bulk export (the zip of mmctl export create) in a
 * side dialog; the server reads it in the background and nothing is
 * imported until an admin picks its team. */
export function UploadImportDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const [file, setFile] = useState<File | undefined>();
  const upload = useUploadImport();
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('imports.uploadTitle')}
      closeLabel={t('imports.close')}
      placement="side"
      size="md"
      onSubmit={(event) => {
        event.preventDefault();
        if (file) upload.mutate(file, { onSuccess: onClose });
      }}
    >
      <Stack variant="form">
        <FileField
          id="import-archive"
          label={t('imports.file')}
          hint={t('imports.fileHint')}
          file={file}
          accept=".zip,application/zip"
          maxBytes={maxArchiveBytes}
          dropLabel={t('imports.drop')}
          chooseLabel={t('imports.choose')}
          emptyLabel={t('imports.empty')}
          clearLabel={t('imports.clear')}
          wrongTypeLabel={t('imports.wrongType')}
          tooLargeLabel={t('imports.tooLarge')}
          onFileChange={setFile}
        />
        <ErrorText error={upload.error} />
      </Stack>
      <DialogFooter>
        <Button variant="secondary" type="button" onClick={onClose}>
          {t('imports.cancel')}
        </Button>
        <Button type="submit" disabled={!file} loading={upload.isPending}>
          {t('imports.send')}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}
