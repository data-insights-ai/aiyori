// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail, RecordStatus, Stack } from '@data-insights-ai/ui';

import { useTranslation } from 'react-i18next';

import { FormDialog } from '../../../ui/page/dialogs';
import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { ErrorText } from '../../../ui/ErrorText';
import { type AgentScope, useCreateSkill, useSkills } from './skillQueries';
import { SkillDialog, SkillState } from './SkillDialog';
import { SkillFileFields, SkillRefusal, useSkillFiles } from './SkillUpload';

/** The skills of one scope the caller manages: of ownerId, or of every
 * owner when it is absent (an admin's); "New skill" adds one for
 * ownerId, or the caller (person) and the organization without it. Each row opens the skill. */
export function SkillPanel({
  label,
  note,
  scope,
  ownerId,
  ownerName,
  upload = true,
}: {
  label: string;
  note: string;
  scope: AgentScope;
  ownerId?: string;
  ownerName?: (id: string) => string;
  /** Whether it adds skills; an admin's list of people's does not. */
  upload?: boolean;
}) {
  const { t } = useTranslation();
  const list = useSkills(scope, ownerId);
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = list.data?.find((s) => s.id === opened.opened);
  const owner = (id: string | undefined) => (ownerName && id ? ownerName(id) : undefined);
  return (
    <Stack gap={16}>
      <Collection
        title={label}
        note={note}
        newLabel={t('skills.add')}
        onNew={upload ? creating.start : undefined}
        pending={list.isPending}
        empty={list.data?.length === 0 && { title: t('skills.none'), body: t('skills.noneBody') }}
      >
        {list.data?.map((s) => (
          <RecordRow
            key={s.id}
            title={s.name}
            onOpen={() => {
              opened.open(s.id);
            }}
          >
            <RecordDetail>
              {[owner(s.ownerId), s.description].filter(Boolean).join(' · ')}
            </RecordDetail>
            <RecordStatus>
              <SkillState skill={s} />
            </RecordStatus>
          </RecordRow>
        ))}
      </Collection>
      <ErrorText error={list.error} />
      {open && <SkillDialog skill={open} onClose={opened.close} owner={owner(open.ownerId)} />}
      {creating.opened && <NewSkill scope={scope} ownerId={ownerId} onClose={creating.close} />}
    </Stack>
  );
}

function NewSkill({
  scope,
  ownerId,
  onClose,
}: {
  scope: AgentScope;
  ownerId: string | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const create = useCreateSkill();
  const files = useSkillFiles();
  return (
    <FormDialog
      eyebrow={t('skills.eyebrow')}
      title={t('skills.add')}
      lede={t('skills.addIntro')}
      submitLabel={t('skills.upload')}
      pending={create.isPending}
      canSubmit={files.ready}
      onClose={onClose}
      onSubmit={() => {
        void files.read()?.then((upload) => {
          create.mutate(
            { ...upload, scope, ...(ownerId && scope !== 'person' ? { ownerId } : {}) },
            { onSuccess: onClose },
          );
        });
      }}
    >
      <SkillFileFields files={files} />
      <SkillRefusal error={create.error} />
    </FormDialog>
  );
}
