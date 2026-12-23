// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, FileField, Notice, NoticeTitle, Toolbar } from '@data-insights-ai/ui';
import { useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { saysError } from '../../../ui/failedChanges';
import { archiveUpload, folderUpload, SkillRefused, type SkillUpload } from './skillQueries';

/** The archive's bound, as the server's for a skill's files together. */
const maxArchive = 2 * 1024 * 1024;

/** The files of a skill being chosen: a folder, or a .zip or .skill
 * archive of it. Folder and archive exclude each other: choosing one
 * clears the other. */
export function useSkillFiles() {
  const [folder, setFolder] = useState<File[] | undefined>();
  const [archive, setArchive] = useState<File | undefined>();
  return {
    folder,
    archive,
    ready: folder !== undefined || archive !== undefined,
    chooseFolder: (files: File[]) => {
      setFolder(files);
      setArchive(undefined);
    },
    chooseArchive: (file: File | undefined) => {
      setArchive(file);
      if (file) setFolder(undefined);
    },
    /** The chosen files, read for the request; undefined without any. */
    read: (): Promise<SkillUpload> | undefined =>
      folder ? folderUpload(folder) : archive && archiveUpload(archive),
    clear: () => {
      setFolder(undefined);
      setArchive(undefined);
    },
  };
}

type SkillFiles = ReturnType<typeof useSkillFiles>;

/** The fields that take a skill's files, in a dialog's or a section's form. */
export function SkillFileFields({ files }: { files: SkillFiles }) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <>
      <FolderPicker folder={files.folder} onFolder={files.chooseFolder} />
      <FileField
        id={`${id}-archive`}
        label={t('skills.archive')}
        file={files.archive}
        accept=".zip,.skill,application/zip"
        maxBytes={maxArchive}
        dropLabel={t('skills.archiveDrop')}
        chooseLabel={t('skills.archiveChoose')}
        emptyLabel={t('skills.archiveEmpty')}
        clearLabel={t('skills.archiveClear')}
        wrongTypeLabel={t('skills.archiveWrongType')}
        tooLargeLabel={t('skills.archiveTooLarge')}
        onFileChange={files.chooseArchive}
      />
    </>
  );
}

/** The button that opens the folder picker, which is the way in from the
 * keyboard too, and the folder chosen. */
function FolderPicker({
  folder,
  onFolder,
}: {
  folder: File[] | undefined;
  onFolder: (files: File[]) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const name = folder?.[0]?.webkitRelativePath.split('/')[0] ?? '';
  return (
    <>
      <Toolbar>
        <Button
          type="button"
          variant="secondary"
          aria-describedby={`${id}-folder`}
          onClick={() => {
            input.current?.click();
          }}
        >
          {t('skills.folder')}
        </Button>
        <span id={`${id}-folder`} className="hint">
          {folder ? t('skills.folderChosen', { name, count: folder.length }) : ''}
        </span>
      </Toolbar>
      <input
        ref={input}
        type="file"
        hidden
        // A folder picker: React does not know the attribute, the browsers do.
        {...{ webkitdirectory: '' }}
        onChange={(event) => {
          const files = event.target.files;
          // A copy: the list is the input's own, which clearing it empties.
          if (files && files.length > 0) onFolder([...files]);
          event.target.value = '';
        }}
      />
    </>
  );
}

/** Why the server refused a skill, in words, or the error as anywhere. */
export function SkillRefusal({ error }: { error: Error | null }) {
  const { t } = useTranslation();
  saysError(error);
  if (error instanceof SkillRefused)
    return (
      <Notice variant="line" tone="danger">
        <NoticeTitle>
          {t(`skills.refused.${error.reason}`, { where: error.where ?? '' })}
        </NoticeTitle>
      </Notice>
    );
  return <ErrorText error={error} conflict={t('skills.nameTaken')} />;
}
