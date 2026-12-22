// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../ui/lists/collection';
import { FormDialog } from '../../ui/page/dialogs';
import { useMe } from '../identity';
import { ErrorText } from '../../ui/ErrorText';
import { useWorkspaceSettings } from '../workspace';
import { GroupDialog } from './GroupDialog';
import { GroupFields } from './GroupFields';
import { useCreateGroup, useGroups } from './queries';
import { PeoplePicker } from '../people/picker';

/** /settings/groups: every group, for everyone signed in (docs/explanation/user-groups.md). Who
 * the workspace's groupCreation allows creates one in a side dialog; a
 * row opens the group with its members, where its creator and admins
 * change it and its members may leave it. */
export function GroupsPage() {
  const { t } = useTranslation();
  const me = useMe().data;
  const groups = useGroups();
  const rule = useWorkspaceSettings().data?.groupCreation;
  const mayCreate = me?.role === 'admin' || rule === 'everyone';
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = groups.data?.find((g) => g.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={groups.error} />}
        title={t('groups.title')}
        note={t('groups.intro')}
        newLabel={t('groups.new')}
        onNew={mayCreate ? creating.start : undefined}
        pending={groups.isPending}
        empty={
          groups.data?.length === 0 && { title: t('groups.empty'), body: t('groups.emptyBody') }
        }
      >
        {groups.data?.map((g) => (
          <RecordRow
            key={g.id}
            title={`@${g.handle}`}
            onOpen={() => {
              opened.open(g.id);
            }}
          >
            <RecordDetail>
              {[
                g.displayName,
                t('groups.count', { count: g.memberIds.length }),
                ...(g.managed ? [t('groups.managedBy', { name: g.managedBy ?? 'SCIM' })] : []),
                ...(g.claim ? [t('groups.claim.by', { name: g.claim.providerName })] : []),
              ].join(' · ')}
            </RecordDetail>
          </RecordRow>
        ))}
      </Collection>
      {me && open && <GroupDialog group={open} me={me} onClose={opened.close} />}
      {creating.opened && <NewGroup onClose={creating.close} />}
    </Stack>
  );
}

/** A new group: its handle, name and first members. */
function NewGroup({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const create = useCreateGroup();
  const [handle, setHandle] = useState('');
  const [name, setName] = useState('');
  const [members, setMembers] = useState<string[]>([]);
  return (
    <FormDialog
      eyebrow={t('groups.eyebrow')}
      title={t('groups.new')}
      submitLabel={t('groups.create')}
      pending={create.isPending}
      onSubmit={() => {
        create.mutate({ handle, displayName: name, memberIds: members }, { onSuccess: onClose });
      }}
      onClose={onClose}
    >
      <GroupFields
        id="new-group"
        handle={handle}
        name={name}
        onHandle={setHandle}
        onName={setName}
      />
      <PeoplePicker
        id="new-group-members"
        label={t('groups.members')}
        values={members}
        onChange={setMembers}
        peopleOnly
      />
      <ErrorText error={create.error} invalid={t('groups.invalid')} conflict={t('groups.taken')} />
    </FormDialog>
  );
}
