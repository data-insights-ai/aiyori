// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { useImageChange } from '../../../ui/page/imageChange';
import { ErrorText } from '../../../ui/ErrorText';
import { type WorkspaceSettings, logoUrl, useDeleteLogo, useSetLogo } from '..';
import './settings.css';

/** The largest logo upload (identity.MaxLogoUpload). */
const maxLogoBytes = 5 * 1024 * 1024;

/** The logo as the read view shows it, or that there is none. */
export function LogoFact({ settings }: { settings: WorkspaceSettings }) {
  const { t } = useTranslation();
  const current = logoUrl(settings);
  if (!current) return t('workspace.logo.none');
  return (
    <img
      className="workspace-logo-preview"
      src={current}
      alt={t('workspace.logo.current', { name: settings.name })}
    />
  );
}

/** The logo's part of the Edit form, saved with the name. The server
 * scales it to 512 pixels and stores it as a new PNG, from which it also
 * draws the installed app's icons. */
export function useLogoChange(settings: WorkspaceSettings) {
  const { t } = useTranslation();
  const image = useImageChange({
    id: 'workspace-logo',
    maxBytes: maxLogoBytes,
    stored: logoUrl(settings) !== undefined,
    set: useSetLogo(),
    remove: useDeleteLogo(),
    labels: {
      file: t('workspace.logo.file'),
      hint: t('workspace.logo.hint'),
      drop: t('workspace.logo.drop'),
      choose: t('workspace.logo.choose'),
      empty: t('workspace.logo.empty'),
      clear: t('workspace.logo.clear'),
      wrongType: t('workspace.logo.wrongType'),
      tooLarge: t('workspace.logo.tooLarge'),
      remove: t('workspace.logo.remove'),
    },
  });
  return {
    ...image,
    field: (
      <>
        {image.field}
        <ErrorText error={image.error} invalid={t('workspace.logo.invalid')} />
      </>
    ),
  };
}
