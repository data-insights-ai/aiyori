// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, TextField } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { useProfile, useUpdateUserProfile } from '../../people';

type User = components['schemas']['User'];

/** A person's name and title (their position), which an admin changes as
 * Mattermost's and Slack's admins do. What the identity provider manages
 * changes there only (updateUserProfile answers 409), so it stays a fact
 * with a note, as on the person's own profile. A disabled account has no
 * profile to read and is not changed (404): its name alone shows. */
export function UserNameAndTitle({ user }: { user: User }) {
  const { t } = useTranslation();
  const profile = useProfile(user.id);
  const set = useUpdateUserProfile();
  const storedTitle = profile.data?.title ?? '';
  const [name, setName] = useState(user.displayName);
  const [title, setTitle] = useState(storedTitle);
  const nameManaged = user.managedBy !== undefined;
  const note = user.managedBy && (
    <p className="hint">
      {t(user.titleManaged ? 'identity.admin.nameTitleManaged' : 'identity.admin.nameManaged', {
        name: user.managedBy,
      })}
    </p>
  );
  const facts = (
    <>
      <FactList layout="stacked">
        <Fact label={t('profile.edit.field.displayName')}>{user.displayName}</Fact>
        {!user.disabled && <Fact label={t('profile.edit.field.title')}>{storedTitle || '—'}</Fact>}
      </FactList>
      {note}
    </>
  );
  if (user.titleManaged || user.disabled) return facts;
  return (
    <SettingsSection
      title={t('identity.admin.profileOf', { name: user.displayName })}
      facts={facts}
      onEdit={() => {
        setName(user.displayName);
        setTitle(storedTitle);
        set.reset();
      }}
      onSave={(done) => {
        // Only what was edited is sent, so the audit log names just that.
        const body = {
          ...(nameManaged || name.trim() === user.displayName ? {} : { displayName: name }),
          ...(title.trim() === storedTitle ? {} : { title }),
        };
        if (Object.keys(body).length === 0) done();
        else set.mutate({ userId: user.id, body }, { onSuccess: done });
      }}
      saving={set.isPending}
    >
      {nameManaged ? (
        note
      ) : (
        <TextField
          id="user-name"
          label={t('profile.edit.field.displayName')}
          hint={t('identity.admin.nameHint')}
          value={name}
          maxLength={100}
          required
          onChange={(event) => {
            setName(event.target.value);
          }}
        />
      )}
      <TextField
        id="user-title"
        label={t('profile.edit.field.title')}
        hint={t('identity.admin.titleHint')}
        value={title}
        maxLength={100}
        onChange={(event) => {
          setTitle(event.target.value);
        }}
      />
      <ErrorText error={set.error} invalid={t('identity.admin.profileInvalid')} />
    </SettingsSection>
  );
}
