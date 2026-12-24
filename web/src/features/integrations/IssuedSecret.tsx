// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Notice,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  SecretReveal,
  Stack,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

/**
 * Secrets shown once, after they are made or replaced: an incoming
 * webhook's URL with its token, and a signing secret, with how to check a
 * request's signature.
 */
export function IssuedSecret({
  name,
  url,
  signing,
}: {
  name: string;
  url?: string | undefined;
  signing?: string | undefined;
}) {
  const { t } = useTranslation();
  const reveal = (kind: 'url' | 'signing', value: string) => (
    <SecretReveal
      title={t(kind === 'url' ? 'integrations.secret.urlTitle' : 'integrations.secret.title', {
        name,
      })}
      body={t(kind === 'url' ? 'integrations.secret.urlBody' : 'integrations.secret.signingBody')}
      label={t(kind === 'url' ? 'integrations.secret.url' : 'integrations.secret.signing')}
      value={value}
      copyLabel={t('identity.copy')}
      copiedLabel={t('identity.copied')}
      failedLabel={t('ui.copyFailed')}
    />
  );
  return (
    <Stack gap={12}>
      {url !== undefined && reveal('url', url)}
      {signing !== undefined && reveal('signing', signing)}
      {signing !== undefined && (
        <Notice variant="line">
          <NoticeText>
            <NoticeTitle>{t('integrations.secret.verifyTitle')}</NoticeTitle>
            <NoticeBody>{t('integrations.secret.verify')}</NoticeBody>
          </NoticeText>
        </Notice>
      )}
    </Stack>
  );
}
