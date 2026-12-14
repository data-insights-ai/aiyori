// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Pagination,
  RecordDetail,
  RecordStatus,
  Stack,
  StatusPill,
  Toolbar,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { DeleteUserButton } from '../../compliance/privacy';
import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { SideDialog } from '../../../ui/page/dialogs';
import { maxUserSearch, useMe, useSetDisabled, useSetRole, useUserPages } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import { useDate } from '../../people';
import { InviteDialog, InviteGuestDialog, PendingInvites } from '../invitations';
import { ListFilters } from '../../../ui/lists/ListFilters';
import { useSignOnOptions } from '../signon';
import { GuestTerms } from './GuestTerms';
import { UserPasskeys } from '../passkeys';
import { RoleSelect } from './RoleSelect';
import { UserNameAndTitle } from './UserNameAndTitle';
import './accounts.css';

type User = components['schemas']['User'];

const pageSize = 25;

/** Whom the list shows: everyone, or the guests with their end. */
type Shown = 'everyone' | 'guests';

/** The page asked for of the people `text` finds, of the guests alone when
 * `only` says so, read from the server one page further as the reader
 * moves on; the pages read stay, so going back costs nothing. */
function usePeoplePage(text: string, page: number, only: Shown) {
  const list = useUserPages(text, 'person', pageSize, only === 'guests' ? 'guest' : undefined);
  const read = list.data?.pages ?? [];
  const current = Math.min(page, Math.max(read.length, 1));
  const shown = read[current - 1]?.items ?? [];
  return {
    list,
    read: read.length,
    current,
    shown,
    pages: Math.max(read.length + (list.hasNextPage ? 1 : 0), 1),
    from: (current - 1) * pageSize,
  };
}

/** One person in the list: their name, address and role, whether nobody
 * confirmed the address, a guest's end, and whether their account is
 * disabled. */
function PersonRow({ user, onOpen }: { user: User; onOpen: () => void }) {
  const { t } = useTranslation();
  const date = useDate();
  const detail = [user.email, t(`identity.role.${user.role}`)];
  if (user.guestUntil) detail.push(t('identity.admin.guestEnds', { when: date(user.guestUntil) }));
  // Nobody proved the address: a member may have registered a colleague's
  // with an invitation link they were handed.
  if (user.emailConfirmed === false) detail.push(t('identity.admin.addressUnconfirmed'));
  if (user.managedBy) detail.push(t('identity.admin.managedBy', { name: user.managedBy }));
  return (
    <RecordRow title={user.displayName} onOpen={onOpen}>
      <RecordDetail>{detail.join(' · ')}</RecordDetail>
      {user.disabled && (
        <RecordStatus>
          <StatusPill tone="warn">{t('identity.admin.disabled')}</StatusPill>
        </RecordStatus>
      )}
    </RecordRow>
  );
}

/** The head's action of the people: "Invite people", or under "SSO only",
 * where people sign in with the provider, "Send recovery invitations" for
 * members who have an account (createInvites refuses the rest; guests
 * have their own). None until the options are read. */
function useInviteAction() {
  const { t } = useTranslation();
  const ssoOnly = useSignOnOptions().data?.ssoOnly;
  if (ssoOnly === undefined) return { ssoOnly: false, newLabel: undefined };
  return { ssoOnly, newLabel: t(ssoOnly ? 'identity.admin.recover' : 'identity.admin.invite') };
}

/** The people, searched by name or address on the server and read page
 * by page, everyone or the guests; "Invite people" and "Invite guest" open
 * their invitations, and each row opens the account: its role, which an
 * admin changes (never their own), a guest's end, disabling or enabling
 * it, and deleting it for good. */
export function People() {
  const { t } = useTranslation();
  const [text, setText] = useState('');
  const [only, setOnly] = useState<Shown>('everyone');
  const [page, setPage] = useState(1);
  const { list, read, current, shown, pages, from } = usePeoplePage(text, page, only);
  const inviting = useCreating();
  const { ssoOnly, newLabel } = useInviteAction();
  const guesting = useCreating();
  const opened = useOpened<string>();
  const open = shown.find((u) => u.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={list.error} />}
        title={t('sections.admin.people')}
        note={t('identity.admin.peopleNote')}
        {...(newLabel ? { newLabel, onNew: inviting.start } : {})}
        search={
          <PeopleFilters
            text={text}
            only={only}
            onChange={(next) => {
              setText(next.text);
              setOnly(next.only);
              setPage(1);
            }}
            onInviteGuest={guesting.start}
          />
        }
        pending={list.isPending}
        empty={
          list.isSuccess &&
          shown.length === 0 && {
            title: t('identity.admin.noMatch'),
            body: t('identity.admin.noMatchBody'),
          }
        }
      >
        {shown.map((user) => (
          <PersonRow
            key={user.id}
            user={user}
            onOpen={() => {
              opened.open(user.id);
            }}
          />
        ))}
        {/* Not the panel's footer, which would take the head's action. */}
        <div className="collection-foot">
          <span>
            {shown.length > 0 &&
              t('identity.admin.shown', { from: from + 1, to: from + shown.length })}
          </span>
          <Pagination
            page={current}
            pages={pages}
            numbered={false}
            onPageChange={(next) => {
              if (next <= read) setPage(next);
              else
                void list.fetchNextPage().then(() => {
                  setPage(next);
                });
            }}
            label={t('identity.admin.pages')}
            previousLabel={t('identity.admin.previous')}
            nextLabel={t('identity.admin.next')}
            pageLabel={t('identity.admin.page')}
          />
        </div>
      </Collection>
      <PendingInvites />
      {open && <PersonDialog user={open} onClose={opened.close} />}
      {inviting.opened && <InviteDialog recovery={ssoOnly} onClose={inviting.close} />}
      {guesting.opened && <InviteGuestDialog onClose={guesting.close} />}
    </Stack>
  );
}

/** The list's search and whom it shows, as every list's (ListFilters),
 * and the guest invitation (the other invitation is the card's create
 * action). */
function PeopleFilters({
  text,
  only,
  onChange,
  onInviteGuest,
}: {
  text: string;
  only: Shown;
  onChange: (next: { text: string; only: Shown }) => void;
  onInviteGuest: () => void;
}) {
  const { t } = useTranslation();
  return (
    <ListFilters
      label={t('sections.admin.people')}
      search={{
        id: 'people-search',
        label: t('identity.admin.search'),
        placeholder: t('identity.admin.searchHint'),
        maxLength: maxUserSearch,
        value: text,
        onChange: (next) => {
          onChange({ text: next, only });
        },
      }}
      choices={[
        {
          name: 'shown',
          label: t('identity.admin.show'),
          value: only,
          values: ['everyone', 'guests'],
          words: (v) => t(v === 'guests' ? 'identity.admin.guests' : 'identity.admin.everyone'),
          onChange: (v) => {
            onChange({ text, only: v === 'guests' ? 'guests' : 'everyone' });
          },
        },
      ]}
      end={
        <Button variant="secondary" onClick={onInviteGuest}>
          {t('identity.admin.inviteGuest')}
        </Button>
      }
    />
  );
}

/** One account, opened from its row: its role, disabling or enabling it,
 * deleting it, removing a passkey of a lost device. Nobody changes,
 * disables or deletes their own. */
function PersonDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const revoke = useSetDisabled();
  const role = useSetRole();
  const self = user.id === me;
  return (
    <SideDialog
      eyebrow={t('identity.admin.personEyebrow')}
      title={user.displayName}
      lede={user.email}
      onClose={onClose}
    >
      <Stack gap={24}>
        {user.role === 'guest' ? (
          <GuestTerms user={user} />
        ) : (
          <RoleSelect
            value={user.role}
            label={t('identity.admin.roleOf', { name: user.displayName })}
            disabled={self || role.isPending}
            onChange={(next) => {
              role.mutate({ userId: user.id, role: next });
            }}
          />
        )}
        {user.kind === 'person' && <UserNameAndTitle user={user} />}
        {self ? (
          // Says why the role cannot be changed, rather than a disabled button.
          <p className="hint">{t('identity.admin.selfHint')}</p>
        ) : (
          <>
            <p className="hint">{t('identity.admin.usersHint')}</p>
            <Toolbar align="end">
              <DeleteUserButton userId={user.id} name={user.displayName} />
              <Button
                variant={user.disabled ? 'secondary' : 'danger'}
                disabled={revoke.isPending}
                onClick={() => {
                  revoke.mutate({ userId: user.id, disabled: !user.disabled });
                }}
              >
                {t(user.disabled ? 'identity.admin.enableUser' : 'identity.admin.disableUser', {
                  name: user.displayName,
                })}
              </Button>
            </Toolbar>
          </>
        )}
        <ErrorText error={revoke.error ?? role.error} />
        <UserPasskeys userId={user.id} name={user.displayName} />
      </Stack>
    </SideDialog>
  );
}
