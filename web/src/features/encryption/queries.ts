// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The page's side of end-to-end encryption: the crypto engine of the
// signed-in person, where they stand, setting up and restoring their keys,
// and each encrypted message as this device opened it.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';

import { browserOf } from '../../app/platform';
import { Explained } from '../../api/problem';
import { prfCeremonies, useMe } from '../identity';
import { Conflict, type EngineOps, type Opened, newPrfSalt, toBase64 } from './crypto';
import { engineOf, keepStore, lostEngines } from './engineClient';
import { encryptionKeys } from './keys';
import { onStalled } from './sealing';

/** The engine of the signed-in person; undefined while nobody is. A new
 * one once the last lost its store (lostEngines). */
export function useEngine(): EngineOps | undefined {
  const me = useMe().data;
  useSyncExternalStore(lostEngines.subscribe, lostEngines.get);
  return me ? engineOf(me.id) : undefined;
}

function engineOrThrow(engine: EngineOps | undefined): EngineOps {
  if (!engine) throw new Error('nobody is signed in');
  return engine;
}

/** Whether the person set up keys and this device is enrolled. */
export function useEncryptionStatus() {
  const engine = useEngine();
  return useQuery({
    queryKey: encryptionKeys.status,
    queryFn: async () => {
      const status = await engineOrThrow(engine).status();
      // A device that holds keys asks that the browser keep them.
      if (status.device) keepStore();
      return status;
    },
    enabled: engine !== undefined,
  });
}

/** This browser and its system, as a device's or passkey's name:
 * "Safari, iPhone". */
export function useDeviceName() {
  const { t } = useTranslation();
  const { browser = t('encryption.unknownBrowser'), system } = browserOf(navigator.userAgent);
  return system ? `${browser}, ${system}` : browser;
}

function useEngineMutation<A, R>(
  fn: (engine: EngineOps, args: A, me: { id: string; name: string }, device: string) => Promise<R>,
) {
  const device = useDeviceName();
  const engine = useEngine();
  const me = useMe().data;
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (args: A) => {
      if (!me) return Promise.reject(new Error('nobody is signed in'));
      return fn(
        engineOrThrow(engine),
        args,
        { id: me.id, name: me.email ?? me.displayName },
        device,
      );
    },
    // After a refusal too: the page stood on what is no longer so.
    onSettled: () => queryClient.invalidateQueries({ queryKey: encryptionKeys.all }),
  });
}

const newPasskey = (me: { id: string; name: string }, label: string) =>
  prfCeremonies.createPrfPasskey({ userId: me.id, name: me.name, label, salt: newPrfSalt() });

/** One of the person's backup passkeys, asked in the browser; except
 * leaves one out (the one being removed). */
async function askPasskey(engine: EngineOps, except?: Uint8Array) {
  const all = await engine.prfInputs();
  const others = except ? all.filter((p) => toBase64(p.credentialId) !== toBase64(except)) : all;
  return prfCeremonies.evaluatePrf(others);
}

/** Sets up the person's first keys with a new passkey, named as given or
 * after this browser, or with `reset`, which the person confirmed, replaces
 * theirs; it answers the recovery code to show once. */
export function useSetUpEncryption(label: string) {
  return useEngineMutation(async (engine, p: { name?: string; reset: boolean }, me, device) => {
    const prf = { ...(await newPasskey(me, label)), name: p.name?.trim() || device };
    return engine.setUp(prf, device, p.reset).catch((e: unknown) => {
      // They have keys after all: another device set them up meanwhile.
      throw e instanceof Conflict ? new Explained('encryption.settings.haveKeys') : e;
    });
  });
}

/** Opens the backup on this device with a passkey or the recovery code. */
export function useRestoreEncryption() {
  return useEngineMutation(async (engine, by: { code: string } | 'passkey', _me, device) => {
    if (by !== 'passkey') return engine.recover(by, device);
    return engine.recover({ prf: await askPasskey(engine) }, device);
  });
}

/** A new recovery code, confirmed with a passkey: the old code and the
 * other passkeys open nothing any more. */
export function useRenewRecoveryCode() {
  return useEngineMutation(async (engine) => engine.renewRecoveryCode(await askPasskey(engine)));
}

/** Adds another passkey that opens the backup, named as given or after
 * this browser. */
export function useAddBackupPasskey(label: string) {
  return useEngineMutation(async (engine, name: string, me, device) =>
    engine.addPasskey({ ...(await newPasskey(me, label)), name: name.trim() || device }),
  );
}

/** Stops a passkey from opening the backup, confirmed with another; it
 * answers the new recovery code. */
export function useRemoveBackupPasskey() {
  return useEngineMutation(async (engine, credentialId: Uint8Array) =>
    engine.removePasskey(credentialId, await askPasskey(engine, credentialId)),
  );
}

/** The person's backup passkeys, by credential id. */
export function useBackupPasskeys(enabled: boolean) {
  const engine = useEngine();
  return useQuery({
    queryKey: encryptionKeys.keys,
    queryFn: () => engineOrThrow(engine).prfInputs(),
    enabled: engine !== undefined && enabled,
  });
}

/** Trusts the identity key a person changed to, by the fingerprint the
 * reader was shown and compared with them. */
export function useAcceptIdentity() {
  return useEngineMutation((engine, shown: { userId: string; fingerprint: string }) =>
    engine.acceptIdentity(shown.userId, shown.fingerprint),
  );
}

/** Marks a person's key compared, by the fingerprint the reader saw. */
export function useVerifyPerson() {
  return useEngineMutation((engine, shown: { userId: string; fingerprint: string }) =>
    engine.verifyPerson(shown.userId, shown.fingerprint),
  );
}

/** Where this device stands in an encrypted channel. */
export function useChannelState(channelId: string) {
  const engine = useEngine();
  return useQuery({
    queryKey: encryptionKeys.group(channelId),
    queryFn: async () => (await engineOrThrow(engine).channel(channelId)) ?? null,
    enabled: engine !== undefined,
  });
}

/** Reads the channel's state again when a send there found this device
 * out of step with the group, so the gate shows why at once. */
export function useStateAfterStall(channelId: string) {
  const queryClient = useQueryClient();
  useEffect(
    () =>
      onStalled((id) => {
        if (id === channelId)
          void queryClient.invalidateQueries({ queryKey: encryptionKeys.group(channelId) });
      }),
    [channelId, queryClient],
  );
}

/** Adds a member to the channel's group, on the reader's action. */
export function useInvite(channelId: string) {
  return useEngineMutation((engine, userId: string) => engine.invite(channelId, userId));
}

/** Starts the channel's next group, on a member's action, when this
 * device cannot follow the group. */
export function useResetChannel(channelId: string) {
  return useEngineMutation((engine) =>
    engine.resetChannel(channelId).catch((e: unknown) => {
      // No reported commit stands (any more): nothing to reset.
      throw e instanceof Conflict ? new Explained('encryption.gate.resetRefused') : e;
    }),
  );
}

// Messages are opened a channel at a time: the engine brings the group in
// step once for all the messages a render asks for.
interface Asked {
  id: string;
  threadRootId?: string;
  ciphertext: string;
}
const queued = new Map<
  string,
  { messages: Map<string, Asked>; done: Promise<Record<string, Opened>> }
>();

function openBatched(engine: EngineOps, channelId: string, m: Asked) {
  let batch = queued.get(channelId);
  if (!batch) {
    const messages = new Map<string, Asked>();
    const done = Promise.resolve().then(() => {
      queued.delete(channelId);
      return engine.read(channelId, [...messages.values()]);
    });
    batch = { messages, done };
    queued.set(channelId, batch);
  }
  batch.messages.set(m.id, m);
  return batch.done.then((all): Opened => all[m.id] ?? { state: 'notYet' });
}

/** A message of an encrypted channel as this device opened it. */
export function useOpened(m: {
  channelId: string;
  id: string;
  threadRootId?: string;
  ciphertext?: string;
}) {
  const engine = useEngine();
  const { ciphertext } = m;
  return useQuery({
    queryKey: encryptionKeys.opened(m.channelId, m.id),
    queryFn: () =>
      openBatched(engineOrThrow(engine), m.channelId, {
        id: m.id,
        ciphertext: ciphertext ?? '',
        ...(m.threadRootId ? { threadRootId: m.threadRootId } : {}),
      }),
    enabled: engine !== undefined && ciphertext !== undefined,
    staleTime: Number.POSITIVE_INFINITY,
  });
}
