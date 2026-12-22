// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Signing out, and forgetting on the way what this browser keeps of the
// person beyond the session.
import { type QueryClient, useMutation, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { type LossAnswer, confirmForgetLoss } from './ForgetDeviceDialog';
import { identityKeys, meQuery, useSignedOut } from './queries';
import { leavingOnPurpose } from './signin/afterSignIn';

type User = components['schemas']['User'];

// What a feature keeps of the person on this browser beyond the session
// (the encryption keys): each registers how to forget it, which signing
// out with forgetDevice calls while the session still allows it.
/** What forgetting answers: cancelled (the person stays signed in), done
 * (nothing to undo), or how to go back should the sign-out then fail,
 * given whom the server, asked after that, says is signed in and when it
 * answered (the query's dataUpdatedAt). */
export type DeviceForgotten = 'done' | 'cancelled' | ((userId: string, at: number) => void);
type DeviceForgetter = (
  userId: string,
  confirmLoss: () => Promise<LossAnswer>,
) => Promise<DeviceForgotten>;
const deviceForgetters = new Set<DeviceForgetter>();

/** Registers how a feature forgets what this browser keeps of the person
 * (signing out and forgetting the device). It calls confirmLoss before it
 * deletes what exists nowhere else: on keep it keeps it, on cancel it
 * answers cancelled and the person stays signed in. Returns how to take
 * it back. */
export function onForgetDevice(forget: DeviceForgetter): () => void {
  deviceForgetters.add(forget);
  return () => {
    deviceForgetters.delete(forget);
  };
}

// A guest's device is never kept: what only it holds goes without a
// question, so a guest cannot leave the encrypted stores behind.
const guestForgets = () => Promise.resolve<LossAnswer>('forget');

type GoBack = (userId: string, at: number) => void;

/** Forgets what this browser keeps of me (onForgetDevice): how to go back
 * from each, or undefined when the person cancelled. */
async function forgetDevice(me: User): Promise<GoBack[] | undefined> {
  const back: GoBack[] = [];
  const confirmLoss = me.role === 'guest' ? guestForgets : confirmForgetLoss;
  for (const forget of deviceForgetters) {
    const forgotten = await forget(me.id, confirmLoss);
    if (forgotten === 'cancelled') return undefined;
    if (typeof forgotten === 'function') back.push(forgotten);
  }
  return back;
}

/** After a sign-out that failed: asks the server who is signed in and
 * goes back only when it names someone (DeviceForgotten). */
async function goBack(queryClient: QueryClient, back: GoBack[]) {
  if (back.length === 0) return;
  const now = await queryClient.query({ ...meQuery, staleTime: 0 }).catch(() => undefined);
  const at = queryClient.getQueryState(identityKeys.me)?.dataUpdatedAt ?? 0;
  if (now) for (const b of back) b(now.id, at);
}

/** Signs out of this browser, or with everywhere of every session. With
 * forgetDevice the browser forgets the person first (onForgetDevice),
 * asking before it loses what only this device holds (cancelled there,
 * nobody is signed out); a guest's always, without asking. Otherwise
 * the device stays set up for the next sign-in (security.md, On a
 * person's device). A sign-out that fails after the device was forgotten
 * asks the server who is signed in: the same person, it goes back
 * (DeviceForgotten), and they may set the device up anew or sign out
 * again; signed out, or with no answer, the device stays forgotten. */
export function useSignOut() {
  const reset = useSignedOut();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({
      everywhere = false,
      forgetDevice: forgetting = false,
    }: {
      everywhere?: boolean;
      forgetDevice?: boolean;
    }) => {
      const me = queryClient.getQueryData<User | null>(identityKeys.me);
      const back = me && (forgetting || me.role === 'guest') ? await forgetDevice(me) : [];
      if (!back) return false;
      try {
        const { error, response } = everywhere
          ? await api.DELETE('/me/sessions')
          : await api.POST('/logout');
        if (error) fail(error, response);
      } catch (e) {
        await goBack(queryClient, back);
        throw e;
      }
      return true;
    },
    onSuccess: async (signedOut) => {
      if (!signedOut) return;
      leavingOnPurpose();
      await reset();
    },
  });
}
