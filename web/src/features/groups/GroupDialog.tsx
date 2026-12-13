// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  DetailSection,
  DetailSectionActions,
  Entry,
  EntryEnd,
  EntryList,
  Fact,
  FactList,
  Stack,
} from '@data-insights-ai/ui';
import { UserRoundMinus } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { DangerPanel, FormDialog, SideDialog } from '../../ui/page/dialogs';
import { SettingsSection } from '../../ui/page/settings';
import { ErrorText } from '../../ui/ErrorText';
import { GroupClaim } from './GroupClaim';
import { GroupFields } from './GroupFields';
import { type Group, mayManage, useDeleteGroup, useGroupMember, useUpdateGroup } from './queries';
import { PeoplePicker } from '../people/picker';
import { Avatar } from '../people/profile';
import { avatarOf, usePeople } from '../people/directory';

/** One group, opened from its row: its handle and name, which its creator
 * and admins change in place, its members, whom they add and remove, and
 * deleting it; a member who does not manage it may leave it. */
export function GroupDialog({
  group,
  me,
  onClose,
}: {
  group: Group;
  me: { id: string; role: string };
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const manage = mayManage(group, me);
  return (
    <SideDialog
      eyebrow={t('groups.eyebrow')}
      title={`@${group.handle}`}
      lede={group.displayName}
      onClose={onClose}
    >
      <Stack gap={24}>
        <About group={group} manage={manage} />
        {me.role === 'admin' && !group.managed && <GroupClaim group={group} />}
        <Members group={group} manage={manage && !group.claim} />
        {!group.managed && (manage || group.memberIds.includes(me.id)) && (
          <Danger group={group} manage={manage} me={me.id} onGone={onClose} />
        )}
      </Stack>
    </SideDialog>
  );
}

function About({ group, manage }: { group: Group; manage: boolean }) {
  const { t } = useTranslation();
  const update = useUpdateGroup(group.id);
  const [handle, setHandle] = useState(group.handle);
  const [name, setName] = useState(group.displayName);
  return (
    <SettingsSection
      title={t('groups.about')}
      editLabel={manage ? t('groups.rename', { handle: group.handle }) : ''}
      saveLabel={t('groups.save')}
      facts={
        <>
          <FactList layout="stacked">
            <Fact label={t('groups.handle')} mono>{`@${group.handle}`}</Fact>
            <Fact label={t('groups.name')}>{group.displayName}</Fact>
            {group.managed && (
              <Fact label={t('groups.managed')}>
                {group.managedBy
                  ? t('groups.managedBy', { name: group.managedBy })
                  : t('groups.managedByProvider')}
              </Fact>
            )}
          </FactList>
        </>
      }
      onEdit={() => {
        setHandle(group.handle);
        setName(group.displayName);
        update.reset();
      }}
      onSave={(done) => {
        update.mutate({ handle, displayName: name }, { onSuccess: done });
      }}
      saving={update.isPending}
    >
      <GroupFields
        id={`group-${group.id}`}
        handle={handle}
        name={name}
        onHandle={setHandle}
        onName={setName}
      />
      <ErrorText error={update.error} invalid={t('groups.invalid')} conflict={t('groups.taken')} />
    </SettingsSection>
  );
}

/** The members, each with a button to remove them for who manages the
 * group, and adding people in a dialog over it. */
function Members({ group, manage }: { group: Group; manage: boolean }) {
  const { t } = useTranslation();
  const people = usePeople();
  const member = useGroupMember(group.id);
  const [adding, setAdding] = useState(false);
  return (
    <DetailSection heading={3} title={t('groups.count', { count: group.memberIds.length })}>
      {manage && (
        <DetailSectionActions>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              setAdding(true);
            }}
          >
            {t('groups.add', { handle: group.handle })}
          </Button>
        </DetailSectionActions>
      )}
      {/* Each entry's end, the remove button, centred on the avatar. */}
      <EntryList label={t('groups.membersOf', { handle: group.handle })} align="center">
        {group.memberIds.map((id) => {
          const person = people(id);
          const label = t('groups.remove', { name: person.displayName, handle: group.handle });
          return (
            <Entry key={id}>
              <span className="member">
                <Avatar {...avatarOf(person)} />
                <bdi>{person.displayName}</bdi>
              </span>
              {manage && (
                <EntryEnd>
                  <Button
                    variant="ghost"
                    size="sm"
                    iconOnly
                    aria-label={label}
                    title={label}
                    loading={member.isPending && member.variables.userId === id}
                    onClick={() => {
                      member.mutate({ userId: id, add: false });
                    }}
                  >
                    <UserRoundMinus aria-hidden />
                  </Button>
                </EntryEnd>
              )}
            </Entry>
          );
        })}
      </EntryList>
      <ErrorText error={member.error} />
      {adding && (
        <AddPeople
          group={group}
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
    </DetailSection>
  );
}

/** Adding people, for the creator and admins. */
function AddPeople({ group, onClose }: { group: Group; onClose: () => void }) {
  const { t } = useTranslation();
  const member = useGroupMember(group.id);
  const [people, setPeople] = useState<string[]>([]);
  const add = async () => {
    for (const userId of people) await member.mutateAsync({ userId, add: true });
    onClose();
  };
  return (
    <FormDialog
      eyebrow={`@${group.handle}`}
      title={t('groups.add', { handle: group.handle })}
      submitLabel={t('groups.addAction', { count: people.length })}
      pending={member.isPending}
      canSubmit={people.length > 0}
      onSubmit={() => {
        add().catch(() => undefined);
      }}
      onClose={onClose}
    >
      <PeoplePicker
        id={`group-${group.id}-add`}
        label={t('groups.members')}
        values={people}
        onChange={setPeople}
        exclude={group.memberIds}
        peopleOnly
      />
      <ErrorText error={member.error} />
    </FormDialog>
  );
}

/** Deleting the group for who manages it, leaving it for a member. */
function Danger({
  group,
  manage,
  me,
  onGone,
}: {
  group: Group;
  manage: boolean;
  me: string;
  onGone: () => void;
}) {
  const { t } = useTranslation();
  const remove = useDeleteGroup(group.id);
  const member = useGroupMember(group.id);
  return (
    <DangerPanel
      actions={[
        manage && {
          title: t('groups.delete', { handle: group.handle }),
          body: t('groups.deleteBody'),
          pending: remove.isPending,
          onClick: () => {
            remove.mutate(undefined, { onSuccess: onGone });
          },
        },
        !manage &&
          !group.claim && {
            title: t('groups.leave', { handle: group.handle }),
            body: t('groups.leaveBody'),
            variant: 'secondary',
            pending: member.isPending,
            onClick: () => {
              member.mutate({ userId: me, add: false });
            },
          },
      ]}
    >
      <ErrorText error={remove.error ?? member.error} />
    </DangerPanel>
  );
}
