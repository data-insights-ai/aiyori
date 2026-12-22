// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Fact, FactList, Loading, Select, Stack, TextField } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useKeptState } from '../../../ui/keptState';
import { SettingsSection } from '../../../ui/page/settings';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { AvatarPanel } from './AvatarPanel';
import { deviceTimeZone, type Profile, type ProfileChange, useProfile, useUpdateProfile } from '..';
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

/** The fields that are chosen, not typed. */
type Shown = ReturnType<typeof shownOf>;

const shownOf = (p: Profile) => ({
  timeZone: p.timeZone,
  timeZoneHidden: p.timeZoneHidden ?? false,
  emailVisible: p.emailVisible ?? false,
});

/** The change to send: only what was edited, so a name stored before a
 * stricter check never stops saving the rest, and never the name, or the
 * title, the identity provider manages (the server answers 409). */
function changeOf(
  profile: Profile,
  values: Record<Field, string>,
  { timeZone, timeZoneHidden, emailVisible }: Shown,
): ProfileChange {
  const before = shownOf(profile);
  const managed = (f: Field) =>
    (f === 'displayName' && profile.managedBy) || (f === 'title' && profile.titleManaged);
  const edited = fields.filter((f) => !managed(f) && values[f].trim() !== profile[f]);
  return {
    ...Object.fromEntries(edited.map((f) => [f, values[f]])),
    ...(timeZone === before.timeZone ? {} : { timeZone }),
    ...(timeZoneHidden === before.timeZoneHidden ? {} : { timeZoneHidden }),
    ...(emailVisible === before.emailVisible ? {} : { emailVisible }),
  };
}

interface Draft {
  /** The change is what differs from here, not from a profile changed since. */
  base: Profile;
  values: Record<Field, string>;
  shown: Shown;
}

const draftOf = (base: Profile): Draft => ({
  base,
  values: typedOf(base),
  shown: shownOf(base),
});

/** The details, as facts or in their fields. What is typed is kept while
 * the person looks at another section, until they save or cancel. */
function ProfileForm({ profile }: { profile: Profile }) {
  const { t } = useTranslation();
  const update = useUpdateProfile();
  const [draft, keep] = useKeptState<Draft>(`profile:${profile.id}`);
  return (
    <SettingsSection
      title={t('profile.edit.details')}
      facts={<ProfileFacts profile={profile} />}
      kept={{
        editing: draft !== undefined,
        forget: () => {
          keep(undefined);
        },
      }}
      onEdit={() => {
        keep(draftOf(profile));
        update.reset();
      }}
      onSave={(done) => {
        const { base, values, shown } = draft ?? draftOf(profile);
        const change = changeOf(base, values, shown);
        if (Object.keys(change).length === 0) done();
        // A promise, for a save that ends after the person left: the hook's
        // error says why one failed.
        else update.mutateAsync(change).then(done, () => undefined);
      }}
      saving={update.isPending}
    >
      <ManagedNote profile={profile} />
      <ProfileFields profile={profile} draft={draft ?? draftOf(profile)} keep={keep} />
      <ErrorText error={update.error} invalid={t('profile.edit.invalid')} />
    </SettingsSection>
  );
}

function ProfileFacts({ profile }: { profile: Profile }) {
  const { t } = useTranslation();
  const yesNo = (yes: boolean) => t(yes ? 'chat.settings.yes' : 'chat.settings.no');
  return (
    <FactList layout="stacked">
      {fields.map((field) => (
        <Fact key={field} label={t(`profile.edit.field.${field}`)}>
          {profile[field] || '—'}
        </Fact>
      ))}
      <Fact label={t('profile.edit.timeZone')}>
        {profile.timeZone ? profile.timeZone.replaceAll('_', ' ') : '—'}
      </Fact>
      <Fact label={t('profile.edit.timeZoneVisible')}>{yesNo(!profile.timeZoneHidden)}</Fact>
      <Fact label={t('profile.edit.emailVisible')}>{yesNo(profile.emailVisible ?? false)}</Fact>
    </FactList>
  );
}

function ProfileFields({
  profile,
  draft,
  keep,
}: {
  profile: Profile;
  draft: Draft;
  keep: (draft: Draft) => void;
}) {
  const { t } = useTranslation();
  const { values, shown } = draft;
  // A name or title the identity provider manages changes there (409 here).
  const editable = fields.filter(
    (f) => !(f === 'displayName' && profile.managedBy) && !(f === 'title' && profile.titleManaged),
  );
  const show = (patch: Partial<Shown>) => {
    keep({ ...draft, shown: { ...shown, ...patch } });
  };
  return (
    <>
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
            keep({ ...draft, values: { ...values, [field]: event.target.value } });
          }}
        />
      ))}
      <TimeZoneSelect
        value={shown.timeZone}
        onChange={(timeZone) => {
          show({ timeZone });
        }}
      />
      <Checkbox
        id="profile-time-zone-visible"
        checked={!shown.timeZoneHidden}
        onChange={(event) => {
          show({ timeZoneHidden: !event.target.checked });
        }}
        label={t('profile.edit.timeZoneVisible')}
        description={t('profile.edit.timeZoneVisibleHint')}
      />
      <Checkbox
        id="profile-email-visible"
        checked={shown.emailVisible}
        onChange={(event) => {
          show({ emailVisible: event.target.checked });
        }}
        label={t('profile.edit.emailVisible')}
        description={t('profile.edit.emailVisibleHint', { email: profile.email ?? '' })}
      />
    </>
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
  const own = deviceTimeZone();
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
      {/* Until the app takes the device's (TimeZoneOffer). */}
      {value === '' && <option value="">—</option>}
      {zones.map((zone) => (
        <option key={zone} value={zone}>
          {zone.replaceAll('_', ' ')}
        </option>
      ))}
    </Select>
  );
}
