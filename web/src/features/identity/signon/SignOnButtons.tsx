// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeTitle, Stack } from '@data-insights-ai/ui';
import { LogIn } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { ErrorText } from '../../../ui/ErrorText';
import { useSignOnOptions, useStartSignOn } from './signOnQueries';

type SignOnStart = components['schemas']['SignOnStart'];
type SignOnButton = components['schemas']['SignOnButton'];

/** A button per single sign-on provider; start is what the sign-on
 * carries (an invitation, a name, a page to return to). offered, when
 * given, are the providers to show instead of every one: an invitation's
 * (getInviteOptions). */
export function SignOnButtons({
  start,
  offered,
}: {
  start: SignOnStart;
  offered?: SignOnButton[];
}) {
  const { t } = useTranslation();
  const options = useSignOnOptions(offered === undefined);
  const signOn = useStartSignOn();
  const providers = offered ?? options.data?.providers ?? [];
  if (providers.length === 0) return null;
  return (
    <Stack gap={8}>
      {providers.map((p) => (
        <Button
          key={p.id}
          type="button"
          variant="secondary"
          size="lg"
          loading={signOn.isPending && signOn.variables.providerId === p.id}
          onClick={() => {
            signOn.mutate({
              providerId: p.id,
              start,
            });
          }}
        >
          <LogIn aria-hidden />
          {t('identity.signOn.with', { name: p.name })}
        </Button>
      ))}
      <ErrorText error={signOn.error} />
    </Stack>
  );
}

/** The outcomes a provider's callback names in ?signOn=. */
const reasons = [
  'failed',
  'refused',
  'unknown',
  'unverified',
  'taken',
  'invite',
  'address',
  'linked',
] as const;
type Reason = (typeof reasons)[number];

function reasonOf(search: string): Reason | undefined {
  const value = new URLSearchParams(search).get('signOn');
  return reasons.find((r) => r === value);
}

/** What a single sign-on that came back says, read once from the URL and
 * announced to screen readers. */
export function SignOnResult() {
  const { t } = useTranslation();
  const [reason] = useState(() => reasonOf(window.location.search));
  if (!reason) return null;
  const notice = (
    <Notice variant="line" tone={reason === 'linked' ? 'ok' : 'danger'}>
      <NoticeTitle>{t(`identity.signOn.result.${reason}`)}</NoticeTitle>
    </Notice>
  );
  // A danger Notice is an alert itself; good news is a status.
  return reason === 'linked' ? <div role="status">{notice}</div> : notice;
}
