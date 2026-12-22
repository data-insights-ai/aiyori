// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Fact, FactList, Loading, Select, Stack, TextField } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { AvatarPanel } from './AvatarPanel';
import { type Profile, type ProfileChange, useProfile, useUpdateProfile } from '..';
import './profiles.css';

/** The signed-in person's own profile, to change. */
export function EditProfilePage() {
  const { t } = useTranslation();
  const me = useMe();
  return me.data ? <EditProfile me={me.data.id} /> : <Loading label={t('ui.loading')} />;
}

function EditProfile({ me }: { me: string }) {
  const { t } = useTranslation();
  const profile = useProfile(me);
  return (
    <Stack>
      <p className="hint">{t('profile.edit.intro')}</p>
      {profile.isPending && <Loading label={t('ui.loading')} />}
      <ErrorText error={profile.error} />
      {profile.data && <AvatarPanel profile={profile.data} />}
      {profile.data && <ProfileForm key={profile.data.id} profile={profile.data} />}
    </Stack>
  );
}

const fields = ['displayName', 'title', 'pronouns', 'phone'] as const;
type Field = (typeof fields)[number];

const limits: Record<Field, number> = { displayName: 100, title: 100, pronouns: 40, phone: 40 };

const typedOf = (p: Profile): Record<Field, string> => ({
  displayName: p.displayName,
  title: p.title,
  pronouns: p.pronouns,
  phone: p.phone,
});

/** The change to send: only what was edited, so a name stored before a
 * stricter check never stops saving the rest, and never the name, or the
 * title, the identity provider manages (the server answers 409). */
function changeOf(
  profile: Profile,
  values: Record<Field, string>,
  timeZone: string,
  emailVisible: boolean,
): ProfileChange {
  const managed = (f: Field) =>
    (f === 'displayName' && profile.managedBy) || (f === 'title' && profile.titleManaged);
  const edited = fields.filter((f) => !managed(f) && values[f].trim() !== profile[f]);
  return {
    ...Object.fromEntries(edited.map((f) => [f, values[f]])),
    ...(timeZone === profile.timeZone ? {} : { timeZone }),
    ...(emailVisible === (profile.emailVisible ?? false) ? {} : { emailVisible }),
  };
}

function ProfileForm({ profile }: { profile: Profile }) {
  const { t } = useTranslation();
  const update = useUpdateProfile();
  // A name or title the identity provider manages changes there (409 here).
  const editable = fields.filter(
    (f) => !(f === 'displayName' && profile.managedBy) && !(f === 'title' && profile.titleManaged),
  );
  // The change is what differs from here, not from a profile changed since.
  const [base, setBase] = useState(profile);
  const [values, setValues] = useState(() => typedOf(profile));
  const [timeZone, setTimeZone] = useState(profile.timeZone);
  const [emailVisible, setEmailVisible] = useState(profile.emailVisible ?? false);
  return (
    <SettingsSection
      title={t('profile.edit.details')}
      facts={
        <FactList layout="stacked">
          {fields.map((field) => (
            <Fact key={field} label={t(`profile.edit.field.${field}`)}>
              {profile[field] || '—'}
            </Fact>
          ))}
          <Fact label={t('profile.edit.timeZone')}>
            {profile.timeZone
              ? profile.timeZone.replaceAll('_', ' ')
              : t('profile.edit.noTimeZone')}
          </Fact>
          <Fact label={t('profile.edit.emailVisible')}>
            {t(profile.emailVisible ? 'chat.settings.yes' : 'chat.settings.no')}
          </Fact>
        </FactList>
      }
      onEdit={() => {
        setBase(profile);
        setValues(typedOf(profile));
        setTimeZone(profile.timeZone);
        setEmailVisible(profile.emailVisible ?? false);
        update.reset();
      }}
      onSave={(done) => {
        const change = changeOf(base, values, timeZone, emailVisible);
        if (Object.keys(change).length === 0) done();
        else update.mutate(change, { onSuccess: done });
      }}
      saving={update.isPending}
    >
      <ManagedNote profile={profile} />
      {editable.map((field) => (
        <TextField
          key={field}
          id={`profile-${field}`}
          label={t(`profile.edit.field.${field}`)}
          hint={t(`profile.edit.field.${field}Hint`)}
          value={values[field]}
          maxLength={limits[field]}
          required={field === 'displayName'}
          {...(field === 'phone' ? { type: 'tel', autoComplete: 'tel' } : {})}
          {...(field === 'displayName' ? { autoComplete: 'name' } : {})}
          onChange={(event) => {
            setValues({ ...values, [field]: event.target.value });
          }}
        />
      ))}
      <TimeZoneSelect value={timeZone} onChange={setTimeZone} />
      <Checkbox
        id="profile-email-visible"
        checked={emailVisible}
        onChange={(event) => {
          setEmailVisible(event.target.checked);
        }}
        label={t('profile.edit.emailVisible')}
        description={t('profile.edit.emailVisibleHint', { email: profile.email ?? '' })}
      />
      <ErrorText error={update.error} invalid={t('profile.edit.invalid')} />
    </SettingsSection>
  );
}

/** What the identity provider manages, which changes there. */
function ManagedNote({ profile }: { profile: Profile }) {
  const { t } = useTranslation();
  if (!profile.managedBy) return null;
  const key = profile.titleManaged ? 'profile.edit.managedTitle' : 'profile.edit.managed';
  return <p>{t(key, { name: profile.managedBy })}</p>;
}

/** Every IANA zone the browser knows, the browser's own first. */
function TimeZoneSelect({ value, onChange }: { value: string; onChange: (zone: string) => void }) {
  const { t } = useTranslation();
  const own = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const zones = [own, ...Intl.supportedValuesOf('timeZone').filter((z) => z !== own)];
  if (value && !zones.includes(value)) zones.push(value);
  return (
    <Select
      id="profile-time-zone"
      label={t('profile.edit.timeZone')}
      hint={t('profile.edit.timeZoneHint')}
      value={value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
    >
      <option value="">{t('profile.edit.noTimeZone')}</option>
      {zones.map((zone) => (
        <option key={zone} value={zone}>
          {zone.replaceAll('_', ' ')}
        </option>
      ))}
    </Select>
  );
}
