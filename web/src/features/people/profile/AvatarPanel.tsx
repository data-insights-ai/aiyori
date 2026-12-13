// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useImageChange } from '../../../ui/page/imageChange';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { Avatar } from './Avatar';
import { maxAvatarSize, type Profile, useRemoveAvatar, useSetAvatar } from '..';

/** One's picture: read as the avatar, or the initials, with where it came
 * from (an upload, or the Google account a sign-in took it from); Edit
 * takes a new image or removes the one shown. Removing an upload shows the
 * Google picture, if any; removing that lasts until the next sign-in with
 * Google, which the checkbox says. */
export function AvatarPanel({ profile }: { profile: Profile }) {
  const { t } = useTranslation();
  const name = profile.displayName;
  const google = profile.avatarSource === 'signOn';
  const image = useImageChange({
    id: 'profile-avatar',
    maxBytes: maxAvatarSize,
    stored: Boolean(profile.avatarVersion),
    set: useSetAvatar(),
    remove: useRemoveAvatar(),
    labels: {
      file: t('profile.edit.avatarFile'),
      hint: t('profile.edit.avatarHint'),
      drop: t('profile.edit.avatarDrop'),
      choose: t('profile.edit.avatarChoose'),
      empty: t('profile.edit.avatarEmpty'),
      clear: t('profile.edit.avatarClear'),
      wrongType: t('profile.edit.avatarWrongType'),
      tooLarge: t('profile.edit.avatarTooLarge'),
      remove: t(google ? 'profile.edit.avatarRemoveGoogle' : 'profile.edit.avatarRemove'),
    },
  });
  return (
    <SettingsSection
      title={t('profile.edit.avatar')}
      facts={
        <Stack gap={12}>
          <Avatar
            name={name}
            userId={profile.id}
            version={profile.avatarVersion}
            size={96}
            alt={t('profile.avatarOf', { name })}
          />
          {profile.avatarSource && (
            <FactList layout="stacked">
              <Fact label={t('profile.edit.avatarSource')}>
                {t(google ? 'profile.edit.avatarFromGoogle' : 'profile.edit.avatarUploaded')}
              </Fact>
            </FactList>
          )}
        </Stack>
      }
      onEdit={image.reset}
      onSave={(done) => {
        // A refused image keeps the form open with its message.
        image.save().then(done, () => undefined);
      }}
      saving={image.pending}
    >
      {image.field}
      <ErrorText error={image.error} invalid={t('profile.edit.avatarInvalid')} />
    </SettingsSection>
  );
}
