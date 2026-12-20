// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail, RecordStatus, Select, Stack } from '@data-insights-ai/ui';
import { type ReactNode, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormDialog } from '../../../ui/page/dialogs';
import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { ErrorText } from '../../../ui/ErrorText';
import type { OwnerChoice } from '..';
import { type AgentScope, useCreateSkill, useSkills } from './skillQueries';
import { SkillDialog, SkillState } from './SkillDialog';
import { SkillFileFields, SkillRefusal, useSkillFiles } from './SkillUpload';

/** The skills of one scope the caller manages: of ownerId, or of every
 * owner when it is absent (an admin's); "New skill" adds one for
 * ownerId, one of owners, or the caller (person) and the organization
 * without either. Each row opens the skill. */
export function SkillPanel({
  label,
  note,
  scope,
  ownerId,
  picker,
  owners = [],
  ownerLabel = '',
  ownerName,
  upload = true,
}: {
  label: string;
  note: string;
  scope: AgentScope;
  ownerId?: string;
  /** The channel or assistant picker, in the toolbar. */
  picker?: ReactNode;
  owners?: OwnerChoice[];
  ownerLabel?: string;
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
        filters={<>{picker}</>}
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
      {creating.opened && (
        <NewSkill
          scope={scope}
          ownerId={ownerId}
          owners={owners}
          ownerLabel={ownerLabel}
          onClose={creating.close}
        />
      )}
    </Stack>
  );
}

function NewSkill({
  scope,
  ownerId,
  owners,
  ownerLabel,
  onClose,
}: {
  scope: AgentScope;
  ownerId: string | undefined;
  owners: OwnerChoice[];
  ownerLabel: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateSkill();
  const files = useSkillFiles();
  // null until one is picked.
  const [owner, setOwner] = useState<string | null>(null);
  const target = ownerId ?? (owner || null) ?? owners[0]?.id;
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
            { ...upload, scope, ...(target && scope !== 'person' ? { ownerId: target } : {}) },
            { onSuccess: onClose },
          );
        });
      }}
    >
      {ownerId === undefined && (
        <OwnerField
          id={`${id}-owner`}
          label={ownerLabel}
          value={target ?? ''}
          onChange={setOwner}
          owners={owners}
        />
      )}
      <SkillFileFields files={files} />
      <SkillRefusal error={create.error} />
    </FormDialog>
  );
}

/** The owner of a new skill, one of owners; nothing without any. */
function OwnerField({
  id,
  label,
  value,
  onChange,
  owners,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (id: string) => void;
  owners: OwnerChoice[];
}) {
  if (owners.length === 0) return null;
  return (
    <Select
      id={id}
      label={label}
      value={value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
      required
    >
      {owners.map((o) => (
        <option key={o.id} value={o.id}>
          {o.name}
        </option>
      ))}
    </Select>
  );
}
