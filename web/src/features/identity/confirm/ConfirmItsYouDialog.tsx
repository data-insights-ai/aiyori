// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, ConfirmDialog, Dialog, DialogFooter } from '@data-insights-ai/ui';
import { useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';

import { ProblemError } from '../../../api/problem';
import { ErrorText, failureText } from '../../../ui/ErrorText';
import { saysError } from '../../../ui/failedChanges';
import { useConfirmSignIn } from '../queries';
import { useMyPasskeys } from '../passkeys';
import { useSignOnLinks, useSignOnOptions, useStartSignOn } from '../signon';
import { PasskeyCancelled } from '../webauthn';
import { answerConfirm, asking } from './confirming';

/** "Confirm it's you" while a change waits for a recent sign-in
 * (confirmItsYou). With a passkey the change goes on at once; with single
 * sign-on the browser goes to the provider and comes back to this page,
 * where the person makes the change again: what the change was is not kept
 * across the redirect, so nothing runs after it unasked, and as whoever
 * the provider signed in. Without either way it says who can help. */
export function ConfirmItsYouDialog() {
  const { t } = useTranslation();
  const open = useSyncExternalStore(asking.subscribe, asking.get);
  const way = useWay(open);
  const confirm = useConfirmSignIn();
  const signOn = useStartSignOn();
  const close = (yes: boolean) => {
    confirm.reset();
    signOn.reset();
    answerConfirm(yes);
  };
  if (open && (way.kind === 'none' || way.kind === 'failed'))
    return (
      <NoWayDialog
        error={way.kind === 'failed' ? way.error : null}
        onClose={() => {
          close(false);
        }}
      />
    );
  const provider = way.kind === 'signOn' ? way.provider : undefined;
  return (
    <ConfirmDialog
      open={open}
      tone="neutral"
      title={t('identity.confirm.title')}
      body={
        provider
          ? t('identity.confirm.signOnBody', { name: provider.name })
          : t('identity.confirm.passkeyBody')
      }
      confirmLabel={
        provider
          ? t('identity.confirm.signOn', { name: provider.name })
          : t('identity.confirm.passkey')
      }
      cancelLabel={t('identity.confirm.cancel')}
      busy={(open && way.kind === 'loading') || confirm.isPending || signOn.isPending}
      {...errorOf(confirm.error ?? signOn.error, t)}
      onConfirm={() => {
        if (provider) {
          const redirectTo = window.location.pathname + window.location.search;
          signOn.mutate({ providerId: provider.id, start: { fresh: true, redirectTo } });
          return;
        }
        confirm.mutate(undefined, {
          onSuccess: () => {
            close(true);
          },
        });
      }}
      onClose={() => {
        close(false);
      }}
    />
  );
}

type Way =
  | { kind: 'loading' | 'passkey' | 'none' }
  | { kind: 'failed'; error: Error }
  | { kind: 'signOn'; provider: { id: string; name: string } };

/** How the person can confirm: a passkey, which is quicker, unless the
 * workspace signs in by its provider; the provider of their sign-on link,
 * known by its id; or no way at all, which only complete answers tell: a
 * read that failed is `failed`. Read only while the question is open. */
function useWay(open: boolean): Way {
  const passkeys = useMyPasskeys(open);
  const links = useSignOnLinks(open);
  const options = useSignOnOptions(open);
  if (passkeys.isPending || links.isPending || options.isPending) return { kind: 'loading' };
  const provider = options.data?.providers.find((p) =>
    links.data?.some((l) => l.providerId === p.id),
  );
  const hasPasskey = (passkeys.data?.length ?? 0) > 0;
  if (provider && (!hasPasskey || options.data?.ssoOnly === true))
    return { kind: 'signOn', provider };
  if (hasPasskey) return { kind: 'passkey' };
  const error = passkeys.error ?? links.error ?? options.error;
  return error ? { kind: 'failed', error } : { kind: 'none' };
}

/** Neither a passkey nor a sign-on link to confirm with: who can help; or
 * the ways could not be read: that, with Try again. */
function NoWayDialog({ error, onClose }: { error: Error | null; onClose: () => void }) {
  const { t } = useTranslation();
  return (
    <Dialog open placement="center" size="sm" title={t('identity.confirm.title')} onClose={onClose}>
      {error ? <ErrorText error={error} /> : <p>{t('identity.confirm.noWay')}</p>}
      <DialogFooter>
        <Button variant="secondary" onClick={onClose}>
          {t('identity.confirm.close')}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

/** What went wrong, as ErrorText would say it: only a refused passkey
 * (400) is the person's to fix by choosing another. */
function errorOf(error: Error | null, t: (key: string) => string): { error?: string } {
  if (!error) return {};
  saysError(error);
  if (error instanceof PasskeyCancelled) return { error: t('identity.error.cancelled') };
  if (error instanceof ProblemError && error.status === 400)
    return { error: t('identity.confirm.failed') };
  if (error instanceof ProblemError && error.status === 429)
    return { error: t('ui.error.tooSoon') };
  return { error: failureText(error, t) };
}
